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

//go:linkname pulledOnly unreadname/testread.pulledOnlyHook
func pulledOnly()

func TestPulledOnlyHook(*testing.T) {
	pulledOnly()
}

//go:linknamestd pulledStd unreadname/testread.pulledStdHook
func pulledStd()

func TestPulledStdHook(*testing.T) {
	pulledStd()
}

// foreignFormat pulls a formatName from another package, so the formatName
// in hooks_test.go stays unread.
//
//go:linkname foreignFormat unreadname/testread/other.formatName
func foreignFormat()
