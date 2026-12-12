package analyzers_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"
)

// TestBareChanReceive verifies the barechanreceive analyzer flags a bare
// receive in a test that a goroutine's unread result can leave hanging, and
// passes the select, exemption, synctest, and non-test shapes. The linedir
// package checks a test file whose //line directive names a non-test file.
func TestBareChanReceive(t *testing.T) {
	t.Parallel()

	const name = "barechanreceive"

	testdata := analysistest.TestData()
	// The SSA builder used by other analyzers panics on the comparable
	// conversion, so run that fixture only with barechanreceive.
	analysistest.Run(t, testdata, findAnalyzer(name), name, name+"/linedir", name+"/testdata/convertedsend")
}
