package barechanreceive

// resultSlots lets the goroutine report its result and exit even when the
// caller has stopped listening.
const resultSlots = 1

func run(onReady func()) error {
	onReady()

	return nil
}

// WaitReady has the reported shape, but outside a test a hang is not a
// stalled test run, so the check leaves it alone.
func WaitReady() error {
	ready := make(chan struct{})
	done := make(chan error, resultSlots)
	onReady := func() { close(ready) }
	go func() {
		done <- run(onReady)
	}()
	<-ready

	return <-done
}
