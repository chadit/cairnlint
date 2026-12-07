package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestUnreadName verifies the unreadname analyzer flags an unread unexported
// constant whose group unused keeps alive, and an unread name in a _test.go
// file, while reads from the external test package, a dot import, a .s file,
// iota groups, and go test entry points keep names quiet.
func TestUnreadName(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAnalyzer("unreadname"),
		"unreadname/constgroup", "unreadname/testread", "unreadname/dotimport")
}

// TestUnreadNameNolint verifies that a //nolint:unreadname comment above a
// const group or a function silences a spec table or a generated copy kept on
// purpose, and nothing outside that declaration. The binary applies the same
// wrapper.
func TestUnreadNameNolint(t *testing.T) {
	t.Parallel()

	wrapped := analyzers.WrapWithNolint([]*analysis.Analyzer{findAnalyzer("unreadname")})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], "unreadname/spectable")
}
