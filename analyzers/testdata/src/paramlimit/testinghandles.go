package paramlimit

import (
	"net/http"
	"testing"
)

// These cases sit outside a _test.go file because the analyzer skips test
// files, while a shared helper package such as testutil still gets checked.

// Not reported: testing handles do not count.
func assertUser(t testing.TB, name, email string, age int) {
	t.Helper()
}

func assertUserT(t *testing.T, name, email string, age int) {
	t.Helper()
}

func benchUser(b *testing.B, name, email string, age int) {
	b.Helper()
}

// Reported: 4 domain parameters remain after the testing handle.
func checkProfile(t *testing.T, name, email string, age int, role string) { // want `checkProfile has 4 domain parameters`
	t.Helper()
}

// Not reported: a fuzz handle does not count.
func fuzzUser(f *testing.F, name, email string, age int) {
	f.Helper()
}

// Not reported: the rule's ACCEPTABLE testing-handle example.
func assertCreateRequest(t testing.TB, r *http.Request, accountID string, defaults ProxyDefaults) {
	t.Helper()
}
