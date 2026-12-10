package spectable

import "testing"

// Context sizes from the loong64 sigcontext layout, as
// runtime/export_debug_loong64_test.go copies them.
//
//nolint:unreadname // the loong64 kernel sigcontext layout lists every size
const (
	sctxInfoSize = 4 + 4 + 8
	fpuCtxSize   = 8*32 + 8 + 4
	lsxCtxSize   = 8*64 + 8 + 4
)

// The go/types generator copies this helper from here into
// go/types/util_test.go, where go/types tests read it, as with
// cmd/compile/internal/types2/util_test.go.
//
//nolint:unreadname // source of the generated go/types/util_test.go copy
func ScopeComment(comment string) string { return comment }

// Reported: the directives above cover their own declarations only.
func scratchBuffer() []byte { // want `^func scratchBuffer in a _test\.go file is never read by the package's tests; delete it$`
	return []byte("scratch")
}

func TestIsFloat(t *testing.T) {
	if !IsFloat(4) {
		t.Fatal("encoding 4 is a float")
	}
}
