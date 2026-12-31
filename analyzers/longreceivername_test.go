package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestLongReceiverName verifies the longreceivername analyzer flags receiver
// names over two characters in source and test files, and leaves short names
// and the names selfreceiver reports alone. The generated-file wrapper is on
// so the generated fixture stays silent, as it does in the built binary.
func TestLongReceiverName(t *testing.T) {
	t.Parallel()

	const analyzerName = "longreceivername"

	wrapped := analyzers.WrapSkipGenerated([]*analysis.Analyzer{findAnalyzer(analyzerName)})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], analyzerName)
}
