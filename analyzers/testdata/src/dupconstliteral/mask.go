package dupconstliteral

import "dupconstliteral/dep"

// localMask is as wide as dep.Mask in every build.
type localMask dep.Mask

// maskMark is U+00FF where dep.Mask is a uint8 and U+FFFF where it is a
// uint16, since ^ sets every bit the type has, and localMaskMark varies the
// same way through localMask. maskLetter is "A" at either width.
const (
	maskMark      = string(rune(^dep.Mask(0)))
	localMaskMark = string(rune(^localMask(1)))
	maskLetter    = string(rune(dep.Mask('A')))
)

// isMaskMark and isLocalMaskMark keep their literals: outside linux, the
// constants hold U+FFFF and U+FFFE.
func isMaskMark(mark string) bool {
	return mark == "ÿ"
}

func isLocalMaskMark(mark string) bool {
	return mark == "þ"
}

func isMaskLetter(mark string) bool {
	return mark == "A" // want `string literal "A" duplicates constant maskLetter`
}
