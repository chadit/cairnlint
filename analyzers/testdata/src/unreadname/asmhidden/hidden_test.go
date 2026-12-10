package asmhidden

// Quiet for frame: stride.h could name frame__size, and the analyzer cannot
// open it.
type frame struct{ pc, sp uintptr }

// Quiet for sample: stride.h could name ·sample.
var sample uint64

// Reported for label despite the missing header, because go_asm.h writes no
// macro for a type that is not a struct, so no header can read it.
type label string // want `^type label in a _test.go file is never read by the package's tests; delete it$`
