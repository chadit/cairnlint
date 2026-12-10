package asmread

import (
	"runtime"
	"testing"
)

// Quiet for testBuild: frame_amd64.s reads it as const_testBuild.
const testBuild = 1

// Quiet for frame: frame_amd64.s reads its frame__size macro.
type frame struct{ pc, sp uintptr }

// Quiet for regs: frame_amd64.s reads its regs_sp field offset macro.
type regs struct{ pc, sp uintptr }

// Quiet for sample: frame_amd64.s reads it as ·sample(SB).
var sample uint64 = 8

// Quiet for limit: frame_amd64.s reads it by its package-qualified symbol.
var limit uint64 = 100

// Reported for Args, because frame_amd64.s reads only os·Args, which the
// assembler resolves in package os instead of this one.
var Args []string // want `^var Args in a _test.go file is never read by the package's tests$`

// Reported for fileLocal, because frame_amd64.s reads only ·fileLocal<>, a
// file-local symbol the assembler keeps apart from this package's names.
var fileLocal uint64 // want `^var fileLocal in a _test.go file is never read by the package's tests$`

// Reported for unusedFrame, because no Go file or assembly reads it or its
// layout macros.
type unusedFrame struct{ pc uintptr } // want `^type unusedFrame in a _test.go file is never read by the package's tests; delete it$`

func frameBytes() uint64

// Reported for spareFrame: spare.s gives it a body, but a TEXT line declares
// the function it names, and nothing calls it.
func spareFrame() // want `^func spareFrame in a _test.go file is never read by the package's tests; delete it$`

func TestFrameBytes(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("frameBytes has a real body only on amd64")
	}

	if got := frameBytes(); got != 132 {
		t.Fatalf("frameBytes() = %d, want 132", got)
	}
}
