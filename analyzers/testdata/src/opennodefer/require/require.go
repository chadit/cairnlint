package require

import "testing"

// NoError is a stub for github.com/stretchr/testify/require.NoError, which
// fixtures can't import.
func NoError(t testing.TB, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}
