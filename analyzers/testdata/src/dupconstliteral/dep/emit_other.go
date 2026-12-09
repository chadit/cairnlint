//go:build !linux

package dep

// Emit takes a Word outside linux.
func Emit(name Word) { _ = name }
