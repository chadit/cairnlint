//go:build !linux

package dupconstliteral

// slotTable has eight slots outside linux.
var slotTable [8]int
