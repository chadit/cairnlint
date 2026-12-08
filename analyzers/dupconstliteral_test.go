package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestDupConstLiteral verifies the dupconstliteral analyzer flags a whole
// string literal in each value position when a same-package string constant
// in scope holds its value, and stays silent on const declarations, test
// files, shadowed or out-of-scope constants, and other packages' constants.
// The run wraps the analyzer the way main.go does, so the generated fixture
// stays silent.
func TestDupConstLiteral(t *testing.T) {
	t.Parallel()

	wrapped := analyzers.WrapSkipGenerated([]*analysis.Analyzer{findAnalyzer("dupconstliteral")})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], "dupconstliteral")
}
