package linkdot_test

import (
	"testing"
	_ "unsafe"
)

//go:linkname pulled unreadname/linkdot%2ev2.pulledHook
func pulled()

func TestPulledHook(*testing.T) {
	pulled()
}
