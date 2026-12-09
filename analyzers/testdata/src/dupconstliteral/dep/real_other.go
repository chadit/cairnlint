//go:build !linux

package dep

// Real is a float64 and Wide a float32 outside linux.
type Real float64

type Wide float32
