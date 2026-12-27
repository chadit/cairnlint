package analyzers_test

import (
	"runtime/debug"
	"testing"

	"go.uber.org/goleak"
)

// suiteGCPercent sets the target for new allocations as a percentage of
// the live heap after the last collection. At Go's default of 100, parallel
// type checking takes the race build to about 8 GiB.
const suiteGCPercent = 25

// TestMain verifies no goroutines leak across the test suite.
func TestMain(m *testing.M) {
	debug.SetGCPercent(suiteGCPercent)

	goleak.VerifyTestMain(m)
}
