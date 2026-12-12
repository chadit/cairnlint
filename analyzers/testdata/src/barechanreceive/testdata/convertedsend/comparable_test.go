package convertedsend

// Only the channel is strictly comparable, so the worker sends on done even
// when start returns an error before it calls ready.
func waitForReady[C interface {
	comparable
	~chan error | ~[]byte | ~struct{ value any }
}](start func(ready func()) error) error {
	held := make(chan struct{})
	ready := func() { close(held) }
	done := make(chan error, 1)
	go func() {
		C(done) <- start(ready)
	}()
	<-held // want `receive both in one select$`

	return <-done
}
