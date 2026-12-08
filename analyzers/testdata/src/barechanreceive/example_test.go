package barechanreceive

import (
	"testing"
	"testing/synctest"
)

type fakeServer struct {
	onHeld func()
}

func newFakeServer(onHeld func()) *fakeServer {
	return &fakeServer{onHeld: onHeld}
}

func fetch(srv *fakeServer) error {
	srv.onHeld()

	return nil
}

func handshake() error { return nil }

func serve() error { return nil }

func ping() {}

// Flagged: fetch can fail before the server closes held, so the test hangs
// with the error unread in done.
func TestReportedHandlerFiresHeld(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the early return skips close(ready).
func TestReportedCloseAfterEarlyReturn(t *testing.T) {
	ready := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		if err := handshake(); err != nil {
			done <- err
			return
		}
		close(ready)
		done <- serve()
	}()
	<-ready // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: one select waits on both channels.
func TestPassesSelect(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-held:
	case err := <-done:
		t.Fatalf("fetch ended before reaching the held range: %v", err)
	}
}

// Not flagged: the goroutine closes started before anything can return.
func TestPassesStartedClosedFirst(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		close(started)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a second goroutine always closes stop.
func TestPassesOtherGoroutineFires(t *testing.T) {
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	go func() {
		for range 3 {
			ping()
		}
		close(stop)
	}()
	<-stop
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the body fills the buffered channel one line earlier.
func TestPassesBodyFillsBufferedChannel(t *testing.T) {
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	tmp := make(chan bool, resultSlots)
	tmp <- true
	<-tmp
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a deadlocked bubble fails the test instead of hanging.
func TestPassesSynctestBubble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		held := make(chan struct{})
		srv := newFakeServer(func() { close(held) })
		done := make(chan error, resultSlots)
		go func() {
			done <- fetch(srv)
		}()
		<-held
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

// Not flagged: the result is read before the test waits on held.
func TestPassesResultReceivedFirst(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Flagged: the goroutine that closes held starts only after the receive, so
// it never runs while the test waits.
func TestReportedFiringGoroutineStartsLater(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	<-held // want `receive`
	go func() {
		close(held)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: a send evaluates its value first, so the send on held waits on its
// own receive.
func TestReportedSendWaitsOnItsOwnValue(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	held <- <-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a parenthesized receive is still a select case.
func TestPassesParenthesizedSelectCase(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case (<-held):
	case err := <-done:
		t.Fatalf("fetch ended before reaching the held range: %v", err)
	}
}

// Not flagged: the range over done reads the result before the test waits on
// held.
func TestPassesResultRangedFirst(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for err := range done {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	<-held
}

// Not flagged: the bare receive is the wait for the result itself.
func TestPassesBareReceiveFromResult(t *testing.T) {
	done := make(chan error, resultSlots)
	go func() {
		if err := handshake(); err != nil {
			return
		}
		done <- serve()
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
