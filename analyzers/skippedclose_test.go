package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

// TestSkippedClose verifies the skippedclose analyzer flags a value whose plain Close an earlier exit can skip, and leaves an exit that closes the value, follows a failed open, or runs with another owner alone.
func TestSkippedClose(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAnalyzer("skippedclose"), "skippedclose")
}
