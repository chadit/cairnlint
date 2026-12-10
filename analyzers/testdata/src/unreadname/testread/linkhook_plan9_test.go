package testread_test

import (
	"testing"
	_ "unsafe"
)

//go:linkname hook unreadname/testread_test.callHook

func callHook()

func TestCallHook(*testing.T) {
	callHook()
}
