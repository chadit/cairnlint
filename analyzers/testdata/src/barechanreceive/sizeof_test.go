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
