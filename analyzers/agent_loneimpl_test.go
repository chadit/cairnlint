package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

// TestAgentLoneImpl verifies the agent-only analyzer flags an interface whose
// only implementing type in the tree sits in its own package, while leaving
// alone interfaces with a second implementation here or in another package,
// with no implementation, or with no method set.
func TestAgentLoneImpl(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, findAgentAnalyzer("agentloneimpl"), "agentloneimpl/...")
}
