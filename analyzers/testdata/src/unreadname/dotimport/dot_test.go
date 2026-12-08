package dotimport_test

import (
	"testing"

	. "unreadname/dotimport"
)

func TestHook(t *testing.T) {
	var ran bool

	SetTestHook(func() { ran = true })
	Run()

	if !ran {
		t.Fatal("hook did not run")
	}
}

func TestDotWrites(*testing.T) {
	(DotWriteOnly) = 1

	for DotRangeOnly = range 1 {
	}

	DotCompoundCount++
}

// TestLocalResetHooks declares its own ResetHooks, which shadows the dot import.
func TestLocalResetHooks(t *testing.T) {
	var reset bool

	ResetHooks := func() { reset = true }
	ResetHooks()

	if !reset {
		t.Fatal("local reset did not run")
	}
}
