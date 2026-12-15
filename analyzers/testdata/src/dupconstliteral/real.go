package dupconstliteral

import "dupconstliteral/dep"

// localReal is as precise as dep.Real in every build.
type localReal dep.Real

// A typed float constant is rounded to its type's precision, and a float32
// holds only even integers between 2^24 and 2^25, ties going to the even
// mantissa. So realMark, wideMark, and localRealMark each name a letter at
// float32 precision that sits one away from their letter at float64.
// realLetter is "B" at either precision.
const (
	realMark      = string(rune(dep.Real(16777217) - 16777152))
	wideMark      = string(rune(dep.Wide(16777219) - 16777152))
	localRealMark = string(rune(localReal(16777221) - 16777152))
	realLetter    = string(rune(float32(66)))
)

// A complex64 has float32 parts and a complex128 float64 parts, so
// complexMark and wideComplexMark move by one letter between builds too.
const (
	complexMark     = string(rune(real(dep.Complex(16777223)) - 16777152))
	wideComplexMark = string(rune(real(dep.WideComplex(16777225)) - 16777152))
)

// isRealMark, isWideMark, and isLocalRealMark keep their literals: outside
// linux, the constants hold "A", "D", and "E".
func isRealMark(mark string) bool {
	return mark == "@"
}

func isWideMark(mark string) bool {
	return mark == "C"
}

func isLocalRealMark(mark string) bool {
	return mark == "D"
}

func isRealLetter(mark string) bool {
	return mark == "B" // want `string literal "B" duplicates constant realLetter`
}

// isComplexMark and isWideComplexMark keep their literals: outside linux,
// the constants hold "G" and "H".
func isComplexMark(mark string) bool {
	return mark == "H"
}

func isWideComplexMark(mark string) bool {
	return mark == "I"
}
