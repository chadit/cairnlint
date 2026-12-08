package testread_test

// Quiet: linkhook_plan9_test.go gives hook the link name callHook, so the
// plan9 test calling callHook runs it.
func hook() {}

// Quiet: linkname_test.go, an internal test, pulls externalHook by its
// symbol name.
func externalHook() {}
