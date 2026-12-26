package cfgfieldname_test

import (
	"testing"

	"cfgfieldname/config"
)

// Flagged: a named struct in a test file.
type fixture struct {
	cfg *config.Config // want `struct field cfg only shortens its type`
}

// Flagged: the anonymous row struct of a table test.
func TestLoad(t *testing.T) {
	t.Parallel()

	shared := fixture{cfg: &config.Config{}}

	tests := []struct {
		name string
		cfg  *config.Config // want `struct field cfg only shortens its type`
	}{
		{name: "shared config", cfg: shared.cfg},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if tt.cfg == nil {
				t.Fatal("cfg is nil")
			}
		})
	}
}
