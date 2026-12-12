package barechanreceive

import (
	"testing"
	"time"
)

// Flagged: the timer can fire before the child runs, so replaceChan can point
// ch at a new channel ahead of the close.
func TestReportedHeldClosedInChildAfterParentWaitsOnTimer(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			timeout := time.After(time.Second)
			go func() {
				close(ch)
			}()
			<-timeout
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
