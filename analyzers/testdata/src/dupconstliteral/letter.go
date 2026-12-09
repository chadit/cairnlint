package dupconstliteral

import "dupconstliteral/dep"

// letter converts a rune, so it is "Q" where dep.Letter is a string and 81
// where it is an int32.
const letter = dep.Letter('Q')

// letterBytes keeps its literal: outside linux, []byte(letter) would convert
// an int32, which does not compile.
func letterBytes() []byte {
	return []byte("Q")
}
