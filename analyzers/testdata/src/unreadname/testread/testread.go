// Package testread holds names its own tests read. Its same-package test
// files make the test variant the one that reports, so this file expects no
// diagnostics.
package testread

// Quiet: retryLimit is read only by hooks_test.go.
const (
	defaultWorkers = 4
	retryLimit     = 3
)

// Workers returns the default worker count.
func Workers() int {
	return defaultWorkers
}

// testHookServe and testHookAlias run inside Serve when a test sets them.
var (
	testHookServe func(string)
	testHookAlias func(string)
)

// Serve hands addr to any hook a test set.
func Serve(addr string) {
	if testHookServe != nil {
		testHookServe(addr)
	}

	if testHookAlias != nil {
		testHookAlias(addr)
	}
}
