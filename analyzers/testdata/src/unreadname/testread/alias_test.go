package testread_test

import (
	"testing"

	served "unreadname/testread"
	twin "unreadname/testread"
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

// TestShadowedAlias uses a local Reset field through the same name as the import.
func TestShadowedAlias(t *testing.T) {
	var reset bool

	served := struct{ Reset func() }{Reset: func() { reset = true }}
	served.Reset()

	if !reset {
		t.Fatal("local reset did not run")
	}
}

func TestAliasWrites(*testing.T) {
	(served.AliasWriteOnly) = 1
	served.AliasRecord.Value = 1

	for _, (served.AliasRangeOnly) = range []int{1} {
	}
}

func TestAliasTypeSwitch(*testing.T) {
	var value any

	switch served := value.(type) {
	case served.SwitchCaseType:
		_ = served
	}
}

// ResetServeHook is read through the later import name, twin, only.
func TestSecondImportName(*testing.T) {
	twin.ResetServeHook()
}
