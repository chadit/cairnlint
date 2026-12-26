package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

// TestOpenNoDefer verifies the opennodefer analyzer flags a file opened with os.Open whose only Close is a plain call, and leaves a deferred Close, a file with another owner, and an open with only its error check before the Close alone.
func TestOpenNoDefer(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAnalyzer("opennodefer"), "opennodefer")
}
