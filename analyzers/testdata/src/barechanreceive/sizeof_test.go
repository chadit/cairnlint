package barechanreceive

import (
	"testing"
	"unsafe"
)

// Flagged: unsafe.Sizeof is a constant and never evaluates its operand, so the
// receive inside it reads nothing from done, and the test still hangs when
// fetch fails before the server closes held.
func TestReportedReceiveInsideSizeofReadsNothing(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	_ = unsafe.Sizeof(<-done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: unsafe.Sizeof never calls the function literal inside it, so the
// worker never closes held, and the test still hangs when fetch fails before
// the server closes held.
func TestReportedWorkerCloseInsideSizeofNeverRuns(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		_ = unsafe.Sizeof(func() int {
			close(held)
			return 0
		}())
		done <- fetch(srv)
	}()
	<-held // want `receive both in one select$`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: unsafe.Sizeof never calls the function literal inside it, so out
// still holds done at the send, and the result sits unread while the test
// waits on held.
func TestReportedParameterWriteInsideSizeofNeverRuns(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		_ = unsafe.Sizeof(func() int {
			out = nil
			return 0
		}())
		out <- fetch(srv)
	}(done)
	<-held // want `receive both in one select$`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: unsafe.Sizeof never calls the function literal inside it, so the
// worker's copy out still holds done at the send, and the result sits unread
// while the test waits on held.
func TestReportedCopyWriteInsideSizeofNeverRuns(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	go func() {
		out := done
		_ = unsafe.Sizeof(func() int {
			out = nil
			return 0
		}())
		out <- fetch(srv)
	}()
	<-held // want `receive both in one select$`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: unsafe.Sizeof never calls the function literal inside it, so
// saved still holds the channel the go statement passed, and the receive from
// saved reads the worker's result before the test waits on held.
func TestPassesSaveWriteInsideSizeofNeverRuns(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	saved := done
	_ = unsafe.Sizeof(func() int {
		saved = nil
		return 0
	}())
	done = make(chan error)
	<-saved
	<-held
}
