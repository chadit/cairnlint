//go:build ignore

// The ignore tag keeps this an excluded reader on every GOOS, Plan 9 included.

package testread

import "testing"

func TestPlan9Path(t *testing.T) {
	if plan9Path("x") != "/n/x" {
		t.Fatal("plan9 paths start at /n")
	}
}

func TestPlan9Writes(plan9ParameterOnly *testing.T) {
	plan9ParameterOnly.Helper()
	plan9WriteOnly = 1
	var record struct{ plan9FieldOnly int }
	_ = record.plan9FieldOnly

	for (plan9RangeOnly) = range 1 {
	}
}
