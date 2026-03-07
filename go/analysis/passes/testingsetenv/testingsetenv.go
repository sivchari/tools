// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package testingsetenv

import (
	_ "embed"
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
	"golang.org/x/tools/go/types/typeutil"
	"golang.org/x/tools/internal/analysis/analyzerutil"
	"golang.org/x/tools/internal/typesinternal"
)

//go:embed doc.go
var doc string

var Analyzer = &analysis.Analyzer{
	Name:     "testingsetenv",
	Doc:      analyzerutil.MustExtractDoc(doc, "testingsetenv"),
	URL:      "https://pkg.go.dev/golang.org/x/tools/go/analysis/passes/testingsetenv",
	Requires: []*analysis.Analyzer{inspect.Analyzer},
	Run:      run,
}

func run(pass *analysis.Pass) (any, error) {
	if !typesinternal.Imports(pass.Pkg, "testing") {
		return nil, nil
	}

	inspect := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	info := pass.TypesInfo

	// Track functions that call t.Parallel()
	parallelFuncs := make(map[*ast.FuncDecl]bool)
	parallelFuncLits := make(map[*ast.FuncLit]bool)

	// Track functions that use t.Cleanup for env restoration
	cleanupFuncs := make(map[*ast.FuncDecl]bool)
	cleanupFuncLits := make(map[*ast.FuncLit]bool)

	// Track functions that use defer for env restoration
	deferSetenvFuncs := make(map[*ast.FuncDecl]bool)
	deferSetenvFuncLits := make(map[*ast.FuncLit]bool)

	// Track os.Unsetenv usage
	unsetenvFuncs := make(map[*ast.FuncDecl]bool)
	unsetenvFuncLits := make(map[*ast.FuncLit]bool)

	// First pass: collect metadata about functions
	inspect.Preorder([]ast.Node{(*ast.FuncDecl)(nil), (*ast.FuncLit)(nil)}, func(n ast.Node) {
		var body *ast.BlockStmt
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if fn.Body == nil {
				return
			}
			body = fn.Body
			ast.Inspect(body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.CallExpr:
					if isMethodCall(info, node, "testing", "T", "Parallel") ||
						isMethodCall(info, node, "testing", "B", "Parallel") {
						parallelFuncs[fn] = true
					}
					if isCleanupCall(info, node) {
						cleanupFuncs[fn] = true
					}
					if isFunctionCall(info, node, "os", "Unsetenv") {
						unsetenvFuncs[fn] = true
					}
				case *ast.DeferStmt:
					if isFunctionCall(info, node.Call, "os", "Setenv") {
						deferSetenvFuncs[fn] = true
					}
				}
				return true
			})
		case *ast.FuncLit:
			body = fn.Body
			ast.Inspect(body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.CallExpr:
					if isMethodCall(info, node, "testing", "T", "Parallel") ||
						isMethodCall(info, node, "testing", "B", "Parallel") {
						parallelFuncLits[fn] = true
					}
					if isCleanupCall(info, node) {
						cleanupFuncLits[fn] = true
					}
					if isFunctionCall(info, node, "os", "Unsetenv") {
						unsetenvFuncLits[fn] = true
					}
				case *ast.DeferStmt:
					if isFunctionCall(info, node.Call, "os", "Setenv") {
						deferSetenvFuncLits[fn] = true
					}
				}
				return true
			})
		}
	})

	// Second pass: find os.Setenv calls in test functions
	inspect.WithStack([]ast.Node{(*ast.CallExpr)(nil)}, func(n ast.Node, push bool, stack []ast.Node) bool {
		if !push {
			return true
		}

		call := n.(*ast.CallExpr)

		if !isFunctionCall(info, call, "os", "Setenv") {
			return true
		}

		// Skip os.Setenv calls inside defer statements (restoration pattern)
		for _, node := range stack {
			if _, ok := node.(*ast.DeferStmt); ok {
				return true
			}
		}

		// Skip os.Setenv calls inside t.Cleanup (restoration pattern)
		// Check if any enclosing FuncLit is an argument to t.Cleanup
		for i := len(stack) - 1; i >= 0; i-- {
			if _, ok := stack[i].(*ast.FuncLit); ok {
				// Check if the immediately preceding CallExpr is t.Cleanup
				if i > 0 {
					if parentCall, ok := stack[i-1].(*ast.CallExpr); ok {
						if isCleanupCall(info, parentCall) {
							return true
						}
					}
				}
			}
		}

		// Find enclosing function by walking up the stack
		var enclosingFunc ast.Node
		var isSubtest bool
		var isHelper bool
		var testVar types.Object

		for i := len(stack) - 1; i >= 0; i-- {
			node := stack[i]
			switch fn := node.(type) {
			case *ast.FuncLit:
				if enclosingFunc == nil {
					enclosingFunc = fn
					// Check if this is a subtest
					testVar, isSubtest = isSubtestFunc(info, fn, stack[:i+1])
					if testVar != nil {
						goto found
					}
				}
			case *ast.FuncDecl:
				if enclosingFunc == nil {
					enclosingFunc = fn
				}
				testVar, isHelper = isTestFunc(info, fn)
				if testVar != nil {
					goto found
				}
			}
		}
	found:
		if testVar == nil {
			return true // not in a test function
		}

		// Determine characteristics
		var hasParallel, hasDefer, hasCleanup, hasUnsetenv bool
		var location string

		switch fn := enclosingFunc.(type) {
		case *ast.FuncDecl:
			hasParallel = parallelFuncs[fn]
			hasDefer = deferSetenvFuncs[fn]
			hasCleanup = cleanupFuncs[fn]
			hasUnsetenv = unsetenvFuncs[fn]
			if isHelper {
				location = "helper function"
			} else {
				location = "test function"
			}
		case *ast.FuncLit:
			hasParallel = parallelFuncLits[fn]
			hasDefer = deferSetenvFuncLits[fn]
			hasCleanup = cleanupFuncLits[fn]
			hasUnsetenv = unsetenvFuncLits[fn]
			if isSubtest {
				location = "subtest"
			} else {
				location = "function literal"
			}
		}

		// Build JSON diagnostic for analysis
		diagType := "replaceable"
		if hasParallel {
			diagType = "race_condition"
		}

		// JSON format for easy parsing and sharing
		msg := `{"type":"` + diagType + `","location":"` + location + `","test_var":"` + testVar.Name() + `"`
		if hasParallel {
			msg += `,"has_parallel":true`
		}
		if hasDefer {
			msg += `,"has_defer":true`
		}
		if hasCleanup {
			msg += `,"has_cleanup":true`
		}
		if hasUnsetenv {
			msg += `,"has_unsetenv":true`
		}
		msg += `}`

		pass.Reportf(call.Pos(), "%s", msg)
		return true
	})

	return nil, nil
}

// isTestFunc checks if fn is a test function and returns the testing param.
// It returns (testVar, isHelper) where isHelper is true if the function is a helper
// (has testing param but doesn't start with Test/Benchmark/Fuzz).
func isTestFunc(info *types.Info, fn *ast.FuncDecl) (types.Object, bool) {
	if fn.Type.Params == nil || len(fn.Type.Params.List) == 0 {
		return nil, false
	}

	// Look for a testing.T, testing.B, testing.F, or testing.TB parameter
	for _, param := range fn.Type.Params.List {
		for _, name := range param.Names {
			obj := info.Defs[name]
			if obj == nil {
				continue
			}
			if isTestingType(obj.Type()) {
				isHelper := !isTestName(fn.Name.Name)
				return obj, isHelper
			}
		}
	}
	return nil, false
}

// isSubtestFunc checks if fn is a subtest function literal.
func isSubtestFunc(info *types.Info, fn *ast.FuncLit, path []ast.Node) (types.Object, bool) {
	// Look for t.Run(..., fn) pattern
	for i, node := range path {
		if call, ok := node.(*ast.CallExpr); ok {
			if isMethodCall(info, call, "testing", "T", "Run") ||
				isMethodCall(info, call, "testing", "B", "Run") ||
				isMethodCall(info, call, "testing", "F", "Run") {
				// Check if fn is the second argument
				if len(call.Args) == 2 && i > 0 {
					if fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
						param := fn.Type.Params.List[0]
						if len(param.Names) > 0 {
							obj := info.Defs[param.Names[0]]
							if obj != nil && isTestingType(obj.Type()) {
								return obj, true
							}
						}
					}
				}
			}
		}
	}
	return nil, false
}

func isTestName(name string) bool {
	if len(name) < 4 {
		return false
	}
	switch {
	case len(name) >= 4 && name[:4] == "Test":
		return len(name) == 4 || name[4] >= 'A' && name[4] <= 'Z' || name[4] == '_'
	case len(name) >= 9 && name[:9] == "Benchmark":
		return len(name) == 9 || name[9] >= 'A' && name[9] <= 'Z' || name[9] == '_'
	case len(name) >= 4 && name[:4] == "Fuzz":
		return len(name) == 4 || name[4] >= 'A' && name[4] <= 'Z' || name[4] == '_'
	}
	return false
}

func isTestingType(t types.Type) bool {
	// Check for *testing.T, *testing.B, *testing.F
	if ptr, ok := t.(*types.Pointer); ok {
		if named, ok := ptr.Elem().(*types.Named); ok {
			obj := named.Obj()
			if obj.Pkg() != nil && obj.Pkg().Path() == "testing" &&
				(obj.Name() == "T" || obj.Name() == "B" || obj.Name() == "F") {
				return true
			}
		}
	}
	// Check for testing.TB (interface type)
	if named, ok := t.(*types.Named); ok {
		obj := named.Obj()
		if obj.Pkg() != nil && obj.Pkg().Path() == "testing" && obj.Name() == "TB" {
			return true
		}
	}
	return false
}

func isFunctionCall(info *types.Info, call *ast.CallExpr, pkg, name string) bool {
	fn := typeutil.Callee(info, call)
	if fn == nil {
		return false
	}
	return typesinternal.IsFunctionNamed(fn, pkg, name)
}

func isMethodCall(info *types.Info, call *ast.CallExpr, pkg, typeName, methodName string) bool {
	fn := typeutil.Callee(info, call)
	if fn == nil {
		return false
	}
	return typesinternal.IsMethodNamed(fn, pkg, typeName, methodName)
}

// isCleanupCall checks if call is a call to t.Cleanup, b.Cleanup, or f.Cleanup.
// Note: Cleanup is defined on testing.common which is embedded in T, B, and F.
func isCleanupCall(info *types.Info, call *ast.CallExpr) bool {
	fn := typeutil.Callee(info, call)
	if fn == nil {
		return false
	}
	f, ok := fn.(*types.Func)
	if !ok {
		return false
	}
	if f.Pkg() == nil || f.Pkg().Path() != "testing" {
		return false
	}
	return f.Name() == "Cleanup"
}
