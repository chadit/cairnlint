// Package asmhidden has assembly that includes a header found neither in
// the package directory nor among the toolchain's headers, as one only an
// -asmflags -I directory supplies would be.
package asmhidden

// Quiet for stride: no Go file reads it, but asmhidden_plan9.s includes
// stride.h, which can name const_stride, and the analyzer cannot open it.
// Reported for staleRatio despite the missing header, because go_asm.h
// defines no const_ name for a float, so no header can read it.
const (
	width      = 8
	stride     = 16
	staleRatio = 0.5 // want `^constant staleRatio is never read; delete it$`
)

// Width returns the width.
func Width() int {
	return width
}
