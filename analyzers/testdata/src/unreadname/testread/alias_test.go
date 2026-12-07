package testread_test

import (
	"testing"

	served "unreadname/testread"
)

// SetTestHookAlias is read through the served alias only.
func TestAliasHook(t *testing.T) {
	var calls int

	served.SetTestHookAlias(func(string) { calls++ })
	served.Serve("localhost:0")

	if calls != 1 {
		t.Fatalf("hook ran %d times, want 1", calls)
	}
}
