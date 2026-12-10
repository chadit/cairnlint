package testread

import (
	"flag"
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

// Quiet: alias_test.go calls it through its second import name only.
func ResetServeHook() { testHookServe = nil }

// Quiet: escape_test.go calls it through an escaped import path, which Go's
// loader unquotes to this package's path.
func SetEscapedHook() { testHookAlias = nil }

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

var sampleRows = []string{"a", "b"} // want `^var sampleRows in a _test\.go file is never read by the package's tests; use _ to keep the initializer if its effects are needed$`

// Reported with a note: deleting trace would also drop the -trace flag.
var trace = flag.Bool("trace", false, "print each step") // want `^var trace in a _test\.go file is never read by the package's tests; use _ to keep the initializer if its effects are needed$`

// Reported plainly: a conversion runs no code at init.
var maxRows = int64(100) // want `^var maxRows in a _test\.go file is never read by the package's tests$`

// Quiet: only hooks_plan9_test.go calls it.
func plan9Path(name string) string {
	return "/n/" + name
}

// Quiet: only the plan9 external test calls it.
func Plan9Root() string {
	return "/n"
}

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

func FuzzX(f *testing.F) { f.Skip("name recognition fixture") }

func Example() {}

func ExampleWorkers_second() {}

func TestMain(m *testing.M) { os.Exit(m.Run()) }

func init() {}

// Quiet: a blank name cannot be read.
func _() {}

var _ int

// Reset shares its name with the field on the local recorder in alias_test.go.
func Reset() {} // want `^func Reset in a _test\.go file is never read by the package's tests; delete it$`
