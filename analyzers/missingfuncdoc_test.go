package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestMissingFuncDoc verifies the missingfuncdoc analyzer flags functions and
// methods without doc comment text, and leaves test functions alone only in
// _test.go files. The generated-file wrapper is on because analysistest also
// loads the undocumented main file that go test generates.
func TestMissingFuncDoc(t *testing.T) {
	t.Parallel()

	const analyzerName = "missingfuncdoc"

	wrapped := analyzers.WrapSkipGenerated([]*analysis.Analyzer{findAnalyzer(analyzerName)})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], analyzerName, analyzerName+"/command")
}
