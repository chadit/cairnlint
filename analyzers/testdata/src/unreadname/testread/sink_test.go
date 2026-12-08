package testread

import "testing"

// Quiet: each store keeps the compiler from dropping the measured call, as
// GlobalI does in go1.27.4's src/math/all_test.go, so a benchmark sink is
// write-only on purpose. serve_test.go stores ExternalSink.
var (
	GlobalI      int
	globalSink   int
	ExternalSink int
)

func BenchmarkWorkers(b *testing.B) {
	for range b.N {
		GlobalI = Workers()
	}
}

func BenchmarkWorkersSub(b *testing.B) {
	b.Run("default", func(b *testing.B) {
		for range b.N {
			globalSink = Workers()
		}
	})
}

// Reported: go test never runs a method, so BenchmarkCost's store keeps
// nothing alive, and only that method names costBench.
var lastResult int // want `^var lastResult in a _test\.go file is never read by the package's tests$`

type costBench struct{} // want `^type costBench in a _test\.go file is never read by the package's tests; delete it$`

func (costBench) BenchmarkCost(*testing.B) { lastResult = 1 }
