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
	if len(wrapped) != 1 {
		t.Fatalf("WrapSkipGenerated returned %d analyzers, want 1", len(wrapped))
	}

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], analyzerName)
}

// TestLongReceiverNameParentheses verifies that the analyzer still reports
// long receiver names when the receiver type is parenthesized. The fixture
// stays in a string so formatters can't remove the parentheses.
func TestLongReceiverNameParentheses(t *testing.T) {
	t.Parallel()

	const source = `package billing

type LineItem int

func (item (LineItem)) Credit() bool { // want "receiver name \"item\" is longer than two characters; use one or two initials of LineItem"
	return item < 0
}

func (item *(LineItem)) Add(cents LineItem) { // want "receiver name \"item\" is longer than two characters; use one or two initials of LineItem"
	*item += cents
}
`

	dir, cleanup, err := analysistest.WriteFiles(map[string]string{"billing/item.go": source})
	if err != nil {
		t.Fatalf("write parenthesized receiver fixture: %v", err)
	}

	t.Cleanup(cleanup)

	analysistest.Run(t, dir, findAnalyzer("longreceivername"), "billing")
}
