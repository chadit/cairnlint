package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestDupConstLiteral pins, through the fixture's want comments, each value
// position read, the constant named when several share a value, same-build
// pairs, derived and implicitly repeated constants, conversions and copy, and
// near misses: wrong-typed, out-of-scope, test-file, build-constrained, and
// cgo-only constants, ones reading runtime.GOOS or the word size, and any().
// Wrapping the analyzer as main.go does keeps the generated fixture silent.
func TestDupConstLiteral(t *testing.T) {
	t.Parallel()

	const analyzerName = "dupconstliteral"

	wrapped := analyzers.WrapSkipGenerated([]*analysis.Analyzer{findAnalyzer(analyzerName)})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], analyzerName)
}
