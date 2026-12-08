package dupconstliteral

// slotDigit is "4" on linux and "8" elsewhere, since slotTable's length comes
// from a file each build picks by platform.
const slotDigit = string('0' + rune(len(slotTable)))

// isSlotDigit keeps its literal: outside linux slotDigit holds "8".
func isSlotDigit(digit string) bool {
	return digit == "4"
}
