// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package testingsetenv defines an Analyzer that detects calls to
// os.Setenv in tests.
//
// # Analyzer testingsetenv
//
// testingsetenv: report calls to os.Setenv from test functions
//
// This analyzer detects calls to os.Setenv within test functions.
// In tests that do not call t.Parallel(), os.Setenv can be replaced
// with t.Setenv, which was added in Go 1.17.
//
// In tests that call t.Parallel(), using os.Setenv may cause a race
// condition since environment variables are shared across the process.
//
// Example:
//
//	func TestFoo(t *testing.T) {
//	    os.Setenv("KEY", "value") // can be replaced with t.Setenv("KEY", "value")
//	}
//
//	func TestBar(t *testing.T) {
//	    t.Parallel()
//	    os.Setenv("KEY", "value") // potential race condition
//	}
package testingsetenv
