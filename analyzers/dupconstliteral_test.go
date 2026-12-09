package analyzers_test

import (
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/chadit/cairnlint/analyzers"
)

// TestDupConstLiteral pins, through its fixture's want comments, each value
// position, the constant named, derived constants, conversions, builtins
// taking any string type, and generic calls, plus near misses: constants
// whose type, scope, file, or build does not fit, whose value or type a build
// can change, or that inference rejects. Wrapping the analyzer as main.go
// does keeps the generated fixture silent.
func TestDupConstLiteral(t *testing.T) {
	t.Parallel()

	const analyzerName = "dupconstliteral"

	wrapped := analyzers.WrapSkipGenerated([]*analysis.Analyzer{findAnalyzer(analyzerName)})

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, wrapped[0], analyzerName)

	// x/tools' go/ssa panics building a composite literal whose type
	// parameter's constraint embeds comparable, and the eval runs the whole
	// tool, SSA included, over analyzers/testdata/src, so this fixture has a
	// root of its own.
	analysistest.Run(t, filepath.Join(testdata, "outsideeval"), wrapped[0], "dupconstcomparable")
}
