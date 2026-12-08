package testread_test

import (
	"testing"
	_ "unsafe"
)

//go:linkname pulledHook unreadname/testread.linkedHook
func pulledHook()

func TestLinkedHook(*testing.T) {
	pulledHook()
}
