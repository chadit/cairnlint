package paramlimit

import "testing"

// Not reported: the analyzer skips _test.go files, so this helper's 4 domain
// parameters go uncounted.
func assertProfile(t *testing.T, name, email string, age int, role string) {
	t.Helper()
}
