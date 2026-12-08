// Package asmhidden has assembly that includes a header found neither in
// the package directory nor among the toolchain's headers, as one only an
// -asmflags -I directory supplies would be.
package asmhidden

// Quiet for stride: no Go file reads it, but asmhidden_plan9.s includes
// stride.h, which can name const_stride, and the analyzer cannot open it.
const (
	width  = 8
	stride = 16
)

// Width returns the width.
func Width() int {
	return width
}
