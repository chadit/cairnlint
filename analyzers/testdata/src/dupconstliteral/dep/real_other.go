//go:build !linux

package dep

// Real is a float64 and Wide a float32 outside linux.
type Real float64

type Wide float32

// Complex is a complex128 and WideComplex a complex64 outside linux.
type Complex complex128

type WideComplex complex64
