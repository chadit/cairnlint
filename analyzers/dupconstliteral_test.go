package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestDupConstLiteral runs the dupconstliteral analyzer over its fixture,
// whose want comments pin each value position it reads, the constant it
// names when several share a value, and the near misses it leaves alone:
// wrong-typed, out-of-scope, test-file, other-package, and build-constrained
// constants. The run wraps the analyzer the way main.go does, so the
// generated fixture stays silent.
func TestDupConstLiteral(t *testing.T) {
	t.Parallel()

	const analyzerName = "dupconstliteral"

	wrapped := analyzers.WrapSkipGenerated([]*analysis.Analyzer{findAnalyzer(analyzerName)})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], analyzerName)
}
