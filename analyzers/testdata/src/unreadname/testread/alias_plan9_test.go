package testread_test

import (
	"testing"

	"unreadname/testread"
)

func TestPlan9Root(t *testing.T) {
	if testread.Plan9Root() != "/n" {
		t.Fatal("the plan9 root is /n")
	}
}
