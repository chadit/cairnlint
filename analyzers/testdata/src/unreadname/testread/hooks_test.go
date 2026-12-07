package testread

import (
	"os"
	"testing"
)

// Reported: TestURIPath reads TestURIBucket, but nothing reads TestURIPath.
const (
	TestURIBucket = "bucket-1"
	TestURIPath   = "/images.example.test/" + TestURIBucket + "/" // want `^const TestURIPath in a _test\.go file is never read by the package's tests; delete it$`
)

// Quiet: only the external test package calls these hooks.
func SetTestHookServe(hook func(string)) {
	testHookServe = hook
}

func SetTestHookAlias(hook func(string)) {
	testHookAlias = hook
}

func formatName(name string) string { // want `^func formatName in a _test\.go file is never read by the package's tests; delete it$`
	return "name: " + name
}

// Reported: the only call is its own.
func countdown(steps int) int { // want `^func countdown in a _test\.go file is never read by the package's tests; delete it$`
	if steps == 0 {
		return 0
	}

	return countdown(steps - 1)
}

var sampleRows = []string{"a", "b"} // want `^var sampleRows in a _test\.go file is never read by the package's tests; delete it$`

// Reported: only its own field and method name it.
type node struct { // want `^type node in a _test\.go file is never read by the package's tests; delete it$`
	next *node
}

func (n *node) last() *node {
	if n.next == nil {
		return n
	}

	return n.next.last()
}

type fixture struct{ name string } // want `^type fixture in a _test\.go file is never read by the package's tests; delete it$`

// Reported: go test needs an upper-case letter or digit after Test.
func Testhelper() {} // want `^func Testhelper in a _test\.go file is never read by the package's tests; delete it$`

// Quiet: iota numbers the group, as in encoding/xml/marshal_test.go.
type DriveType int

const (
	HyperDrive DriveType = iota
	ImprobabilityDrive
)

// Quiet: the test calls it without naming T.
func firstOf[T any](items []T) T {
	return items[0]
}

func TestWorkers(t *testing.T) {
	if Workers() < retryLimit || firstOf([]DriveType{ImprobabilityDrive}) != ImprobabilityDrive {
		t.Fatal("workers below the retry limit")
	}
}

// Quiet: go test runs these by name.
func Test386EndToEnd(t *testing.T) { t.Log("386") }

func Benchmark115(b *testing.B) { b.ReportAllocs() }

func FuzzX(f *testing.F) { f.Add("x") }

func Example() {}

func ExampleWorkers_second() {}

func TestMain(m *testing.M) { os.Exit(m.Run()) }

func init() {}

// Quiet: a blank name cannot be read.
func _() {}

var _ int
