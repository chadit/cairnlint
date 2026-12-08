package testread

import _ "unsafe"

// Quiet: the push form of go:linkname lets another package call linkedHook
// through a linker alias that names nothing here, as linkname_x_test.go does.
//
//go:linkname linkedHook
func linkedHook() {}
