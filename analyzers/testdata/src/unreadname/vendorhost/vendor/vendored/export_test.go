package vendored

// Quiet: vendored_x_test.go reads Exported through the import path
// "vendored", which leaves out this package's vendor prefix.
var Exported = true
