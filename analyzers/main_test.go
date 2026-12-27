package analyzers_test

import (
	"runtime/debug"
	"testing"

	"go.uber.org/goleak"
)

// TestMain verifies no goroutines leak across the test suite. It lowers the GC target because the
// parallel analyzer tests each type-check a standard library closure from source, and at the
// default target the uncollected garbage takes the race build to about 8 GiB.
func TestMain(m *testing.M) {
	debug.SetGCPercent(25)

	goleak.VerifyTestMain(m)
}
