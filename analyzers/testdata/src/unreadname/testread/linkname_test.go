package testread

import (
	"testing"
	_ "unsafe"
)

// Quiet: the push form of go:linkname lets another package call linkedHook
// through a linker alias that names nothing here, as linkname_x_test.go does.
//
//go:linkname linkedHook
func linkedHook() {}

// Quiet: linkname_x_test.go pulls pulledOnlyHook by its symbol name, which
// links without a directive here.
func pulledOnlyHook() {}

// Quiet: linkname_x_test.go pulls pulledStdHook with //go:linknamestd, which
// the compiler records as it does //go:linkname. Outside the standard library
// the linker lets any package pull it.
func pulledStdHook() {}

// Quiet: the push form of go:linknamestd works as the push form of
// go:linkname does.
//
//go:linknamestd stdLinkedHook
func stdLinkedHook() {}

// Quiet: samePackagePull below links to samePackageHook by its symbol name.
func samePackageHook() {}

//go:linkname samePackagePull unreadname/testread.samePackageHook
func samePackagePull()

func TestSamePackagePull(*testing.T) {
	samePackagePull()
}

//go:linkname callExternalHook unreadname/testread_test.externalHook
func callExternalHook()

func TestCallExternalHook(*testing.T) {
	callExternalHook()
}
