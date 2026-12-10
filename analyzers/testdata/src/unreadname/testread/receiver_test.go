package testread

import "testing"

type aliasTarget struct{}

// Quiet: describe belongs to aliasTarget, so deleting the alias would break
// the method its receiver declares.
type receiverAlias = aliasTarget

func (receiverAlias) describe() string {
	return "alias target"
}

func TestAliasReceiver(t *testing.T) {
	if got := (aliasTarget{}).describe(); got != "alias target" {
		t.Fatalf("describe() = %q, want %q", got, "alias target")
	}
}
