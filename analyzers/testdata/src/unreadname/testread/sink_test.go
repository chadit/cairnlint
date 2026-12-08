package testread

import "testing"

// Quiet: a store counts as a read, since a benchmark sink is write-only on
// purpose. GlobalI keeps the compiler from dropping the measured call, as it
// does in go1.27.4's src/math/all_test.go. Only a helper stores helperSink,
// as only benchmarkDominators stores domBenchRes in
// src/cmd/compile/internal/ssa/dom_test.go. serve_test.go stores ExternalSink.
var (
	GlobalI      int
	globalSink   int
	helperSink   int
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

func BenchmarkWorkersHelper(b *testing.B) {
	b.ReportAllocs()
	benchmarkWorkers(b)
}

func benchmarkWorkers(b *testing.B) {
	b.Helper()

	for b.Loop() {
		helperSink = Workers()
	}
}

// Quiet: the method's store reads lastResult like any other store.
var lastResult int

// Reported: go test never runs a method, and only that method names
// costBench.
type costBench struct{} // want `^type costBench in a _test\.go file is never read by the package's tests; delete it$`

func (costBench) BenchmarkCost(*testing.B) { lastResult = 1 }
