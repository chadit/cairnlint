package testread

import "testing"

// Quiet: a store counts as a read, since a variable a test only stores to can
// be a sink kept on purpose, as memSink is in go1.27.4's
// src/runtime/pprof/mprof_test.go. hooks_plan9_test.go, alias_test.go, and
// dot_test.go store the others the same way.
var writeOnly int

var rangeKey int

var rangeValue int

var plan9WriteOnly int

var plan9RangeOnly int

// Reported: hooks_plan9_test.go only declares a field with one of these names
// and reads a parameter with the other.
var plan9FieldOnly int // want `^var plan9FieldOnly in a _test\.go file is never read by the package's tests$`

var plan9ParameterOnly int // want `^var plan9ParameterOnly in a _test\.go file is never read by the package's tests$`

var AliasWriteOnly int

var AliasRangeOnly int

var AliasRecord struct{ Value int }

type SwitchCaseType int

var compoundCount int

var indexedValues = []int{0}

var rangeIndex int

// TestWrites stores to each variable through a plain, compound, indexed, and
// range assignment.
func TestWrites(*testing.T) {
	writeOnly = 1
	(writeOnly), compoundCount = 2, 1
	compoundCount += 1
	indexedValues[0] = 1

	for rangeKey, (rangeValue) = range []int{1} {
	}

	for _, indexedValues[rangeIndex] = range []int{1} {
	}
}
