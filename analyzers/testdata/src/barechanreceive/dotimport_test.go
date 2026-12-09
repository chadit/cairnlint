package barechanreceive

import (
	"testing"
	. "testing/synctest"
)

// Not flagged: a dot-imported Test starts the same bubble, which fails the test
// on deadlock instead of hanging.
func TestPassesDotImportedSynctestBubble(t *testing.T) {
	Test(t, func(t *testing.T) {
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
