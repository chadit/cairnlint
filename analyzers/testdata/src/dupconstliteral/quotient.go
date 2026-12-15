package dupconstliteral

import "dupconstliteral/dep"

// localNumber divides the way dep.Number does in every build.
type localNumber dep.Number

// Integer division truncates and float division does not, so quotientMark
// and localQuotientMark are "2" and "6" where dep.Number is an int32 and "3"
// and "7" where it is a float64. quotientDigit divides nothing, and dep.Mask
// is an integer at either width, so it is "9" in every build.
const (
	quotientMark      = string('0' + rune(dep.Number(3)/2*2))
	localQuotientMark = string('0' + rune(localNumber(7)/2*2))
	quotientDigit     = string('0' + rune(dep.Mask(3)*3))
)

// isQuotientMark and isLocalQuotientMark keep their literals: outside linux,
// the constants hold "3" and "7".
func isQuotientMark(mark string) bool {
	return mark == "2"
}

func isLocalQuotientMark(mark string) bool {
	return mark == "6"
}

func isQuotientDigit(mark string) bool {
	return mark == "9" // want `string literal "9" duplicates constant quotientDigit`
}
