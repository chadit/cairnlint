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

// genericResult carries a T ahead of err, so err's offset and the struct's
// size and alignment depend on T.
type genericResult[T any] struct {
	value T
	err   error
}

// Flagged: unsafe.Alignof, Offsetof, and Sizeof never evaluate their operands,
// even when T keeps their results from being constants, so no receive inside
// them reads from done, and the helper still hangs when fetch fails before
// the server closes held.
func reportedReceiveInsideGenericUnsafeCallReadsNothing[T any](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan genericResult[T], resultSlots)
	go func() {
		done <- genericResult[T]{err: fetch(srv)}
	}()
	_ = unsafe.Alignof(<-done)
	_ = unsafe.Offsetof((<-done).err)
	_ = unsafe.Sizeof(<-done)
	<-held // want `receive both in one select$`
	if result := <-done; result.err != nil {
		t.Fatal(result.err)
	}
}

func TestGenericUnsafeHelpersRun(t *testing.T) {
	reportedReceiveInsideGenericUnsafeCallReadsNothing[int](t)
	passesWorkerInsideGenericSizeof(0)
}

// Sizeof never starts this worker or waits on held, even though the
// function literal would hang if it ran.
func passesWorkerInsideGenericSizeof[T any](zero T) {
	_ = unsafe.Sizeof(func() T {
		held := make(chan struct{})
		done := make(chan error, resultSlots)
		go func() { done <- serve() }()
		<-held
		<-done

		return zero
	}())
}
