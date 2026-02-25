// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package a

import (
	"os"
	"testing"
)

// Basic case: os.Setenv in test function (should be replaced with t.Setenv)
func TestBasicSetenv(t *testing.T) {
	os.Setenv("KEY", "value") // want `\{"type":"replaceable","location":"test function","test_var":"t"\}`
}

// Test with t.Parallel - potential race condition
func TestParallelSetenv(t *testing.T) {
	t.Parallel()
	os.Setenv("KEY", "value") // want `\{"type":"race_condition","location":"test function","test_var":"t","has_parallel":true\}`
}

// Test with defer os.Setenv for restoration
// The defer os.Setenv is skipped (restoration pattern), only the main os.Setenv is reported
func TestDeferSetenv(t *testing.T) {
	defer os.Setenv("KEY", os.Getenv("KEY")) // no report (restoration)
	os.Setenv("KEY", "value")                // want `\{"type":"replaceable","location":"test function","test_var":"t","has_defer":true\}`
}

// Test with t.Cleanup
// The os.Setenv inside t.Cleanup is skipped (restoration pattern)
func TestCleanupSetenv(t *testing.T) {
	orig := os.Getenv("KEY")
	t.Cleanup(func() { os.Setenv("KEY", orig) }) // no report (restoration)
	os.Setenv("KEY", "value")                    // want `\{"type":"replaceable","location":"test function","test_var":"t","has_cleanup":true\}`
}

// Test with os.Unsetenv
func TestUnsetenvSetenv(t *testing.T) {
	os.Setenv("KEY", "value") // want `\{"type":"replaceable","location":"test function","test_var":"t","has_unsetenv":true\}`
	os.Unsetenv("KEY")
}

// Subtest case
func TestSubtest(t *testing.T) {
	t.Run("sub", func(t *testing.T) {
		os.Setenv("KEY", "value") // want `\{"type":"replaceable","location":"subtest","test_var":"t"\}`
	})
}

// Subtest with t.Parallel
func TestSubtestParallel(t *testing.T) {
	t.Run("sub", func(t *testing.T) {
		t.Parallel()
		os.Setenv("KEY", "value") // want `\{"type":"race_condition","location":"subtest","test_var":"t","has_parallel":true\}`
	})
}

// Benchmark case
func BenchmarkSetenv(b *testing.B) {
	for i := 0; i < b.N; i++ {
		os.Setenv("KEY", "value") // want `\{"type":"replaceable","location":"test function","test_var":"b"\}`
	}
}

// Fuzz case
func FuzzSetenv(f *testing.F) {
	os.Setenv("KEY", "value") // want `\{"type":"replaceable","location":"test function","test_var":"f"\}`
}

// Helper function without testing parameter - should not report
func helperFunc() {
	os.Setenv("KEY", "value") // no report (no testing parameter)
}

// Helper function with *testing.T parameter - should report
func helperWithT(t *testing.T) {
	os.Setenv("KEY", "value") // want `\{"type":"replaceable","location":"helper function","test_var":"t"\}`
}

// Helper function with testing.TB parameter - should report
func helperWithTB(tb testing.TB) {
	os.Setenv("KEY", "value") // want `\{"type":"replaceable","location":"helper function","test_var":"tb"\}`
}

// Multiple os.Setenv calls
func TestMultipleSetenv(t *testing.T) {
	os.Setenv("KEY1", "value1") // want `\{"type":"replaceable","location":"test function","test_var":"t"\}`
	os.Setenv("KEY2", "value2") // want `\{"type":"replaceable","location":"test function","test_var":"t"\}`
}
