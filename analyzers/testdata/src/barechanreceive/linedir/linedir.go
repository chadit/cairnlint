package linedir

// resultSlots lets the goroutine report its result and exit even when the
// caller has stopped listening.
const resultSlots = 1

// run stands in for the code under test, giving the test file a worker that
// signals readiness before it returns a result.
func run(onReady func()) error {
	onReady()

	return nil
}
