package dupconstliteral

import "dupconstliteral/dep"

// localCount is an integer or a float32 wherever dep.Count is.
type localCount dep.Count

// A float32 holds only even integers between 2^24 and 2^25, ties going to the
// even mantissa. So countMark and localCountMark are "1" and "3" where
// dep.Count is an int32 and "0" and "4" where it is a float32. countDigit
// reads dep.Tally, an integer at either width, and stays below 2^24, which a
// float32 holds exactly, so it is "5" in every build.
const (
	countMark      = string('0' + rune(dep.Count(16777217)-16777216))
	localCountMark = string('0' + rune(localCount(16777219)-16777216))
	countDigit     = string('0' + rune(dep.Tally(16777215)-16777210))
)

// isCountMark and isLocalCountMark keep their literals: outside linux, the
// constants hold "0" and "4".
func isCountMark(mark string) bool {
	return mark == "1"
}

func isLocalCountMark(mark string) bool {
	return mark == "3"
}

func isCountDigit(mark string) bool {
	return mark == "5" // want `string literal "5" duplicates constant countDigit`
}
