package testread_test

import (
	"testing"

	"unreadname/t\x65stread"
)

func TestEscapedHook(*testing.T) {
	testread.SetEscapedHook()
}
