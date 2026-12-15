package dupconstliteral

import "unsafe"

// wordDigit is "8" on a 64-bit target and "4" on a 32-bit one, and
// highBitDigit is "1" and "0", since both read the target's word size.
const (
	wordDigit    = string('0' + rune(unsafe.Sizeof(uintptr(0))))
	highBitDigit = string('0' + rune(^uint(0)>>63))
)

// isWordDigit keeps its literals: on 386 the constants hold "4" and "0".
func isWordDigit(digit string) bool {
	return digit == "8" || digit == "1"
}
