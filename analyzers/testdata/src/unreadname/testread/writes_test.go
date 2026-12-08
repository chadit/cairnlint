package testread

import "testing"

var writeOnly int // want `^var writeOnly in a _test\.go file is never read by the package's tests$`

var rangeKey int // want `^var rangeKey in a _test\.go file is never read by the package's tests$`

var rangeValue int // want `^var rangeValue in a _test\.go file is never read by the package's tests$`

var plan9WriteOnly int // want `^var plan9WriteOnly in a _test\.go file is never read by the package's tests$`

var plan9RangeOnly int // want `^var plan9RangeOnly in a _test\.go file is never read by the package's tests$`

var plan9FieldOnly int // want `^var plan9FieldOnly in a _test\.go file is never read by the package's tests$`

var plan9ParameterOnly int // want `^var plan9ParameterOnly in a _test\.go file is never read by the package's tests$`

var AliasWriteOnly int // want `^var AliasWriteOnly in a _test\.go file is never read by the package's tests$`

var AliasRangeOnly int // want `^var AliasRangeOnly in a _test\.go file is never read by the package's tests$`

var AliasRecord struct{ Value int }

type SwitchCaseType int

var compoundCount int

var indexedValues = []int{0}

var rangeIndex int

// TestWrites exercises assignment targets that do and do not read a value.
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
