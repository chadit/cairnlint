package dotimport

// Quiet: dot_test.go calls it without a qualifier.
func SetTestHook(hook func()) {
	testHook = hook
}

// Reported: dot_test.go calls only a local ResetHooks that shadows it.
func ResetHooks() { // want `^func ResetHooks in a _test\.go file is never read by the package's tests; delete it$`
	testHook = nil
}

// Quiet: dot_test.go stores them without a qualifier, and a store is a read.
var DotWriteOnly int

var DotRangeOnly int

var DotCompoundCount int
