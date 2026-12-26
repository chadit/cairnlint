package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

// TestCfgFieldName verifies the cfgfieldname analyzer flags struct fields named cfg that point to a Config,
// and leaves parameters, variables, and other field names and types alone.
func TestCfgFieldName(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAnalyzer("cfgfieldname"), "cfgfieldname")
}
