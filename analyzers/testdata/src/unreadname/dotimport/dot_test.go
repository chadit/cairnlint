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
