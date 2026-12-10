//line cases.tmpl:1
package linedir

import "testing"

// Flagged: the //line directive above names a file without the _test.go
// suffix, but go test still builds this file into the test run, so the
// check reads the file by its real name.
func TestReportedUnderLineDirective(t *testing.T) {
	ready := make(chan struct{})
	done := make(chan error, resultSlots)
	onReady := func() { close(ready) }
	go func() {
		done <- run(onReady)
	}()
	<-ready // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
