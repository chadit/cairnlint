package dupconstliteral

import "testing"

// fixtureOnly is declared in a test file, so the literal fixtureName returns
// does not duplicate it.
const fixtureOnly = "fixture-only"

// A test keeps its expected value as its own literal, even when a
// non-test constant holds the same text.
func TestThawLabels(t *testing.T) {
	labels := thawLabels("restore")
	if labels[labelOperation] != "thaw" {
		t.Fatalf("operation label = %q", labels[labelOperation])
	}

	if got := fixtureName(""); got != fixtureOnly {
		t.Fatalf("fixture name = %q", got)
	}
}
