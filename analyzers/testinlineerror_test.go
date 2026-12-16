package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

// TestTestInlineError verifies the testinlineerror analyzer flags errors.New with a string literal returned in a _test.go file, and leaves sentinels, wrapped errors, computed messages, other packages' New, and production files alone.
func TestTestInlineError(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAnalyzer("testinlineerror"), "testinlineerror")
}
