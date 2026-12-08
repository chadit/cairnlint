// Package testread holds names its own tests read. Its plain variant and its
// test variant both check this file, and the plain one counts its tests'
// reads by name.
package testread

// Quiet for retryLimit, which only hooks_test.go reads. Reported for
// staleWorkers by both variants, so a -test=false run reports it too.
const (
	defaultWorkers = 4
	retryLimit     = 3
	staleWorkers   = 8 // want `^constant staleWorkers is never read; staticcheck's unused keeps it because another constant in its group is used, so delete it$`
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
