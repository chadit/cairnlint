package vendored_test

import (
	"testing"

	. "vendored"
)

func TestExported(t *testing.T) {
	if !Exported {
		t.Fatal("Exported is false")
	}
}
