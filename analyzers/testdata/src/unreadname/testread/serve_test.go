package testread_test

import (
	"testing"

	"unreadname/testread"
)

// Reported: nothing in the external test package calls it.
func ServeLog() []string { // want `^func ServeLog in a _test\.go file is never read by the package's tests; delete it$`
	return nil
}

// Quiet: TestServeHook calls it.
func NewRecorder() *[]string {
	return new([]string)
}

func TestServeHook(t *testing.T) {
	seen := NewRecorder()
	testread.SetTestHookServe(func(addr string) { *seen = append(*seen, addr) })
	testread.Serve("localhost:0")

	if len(*seen) != 1 {
		t.Fatalf("hook saw %d addresses, want 1", len(*seen))
	}
}

func BenchmarkExternalWorkers(b *testing.B) {
	for range b.N {
		testread.ExternalSink = testread.Workers()
	}
}
