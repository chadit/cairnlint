// Package spectable keeps constant tables that copy a spec on purpose, each
// silenced by a //nolint:unreadname comment above its group. Its test file
// makes the test variant the one that reports, so this file expects no
// diagnostics.
package spectable

// Base type encodings, the value of AttrEncoding in a TagBaseType entry, as
// debug/dwarf/const.go lists them.
//
//nolint:unreadname // DWARF 4 section 7.8 lists every encoding, read or not
const (
	encAddress      = 0x01
	encBoolean      = 0x02
	encComplexFloat = 0x03
	encFloat        = 0x04
	encSigned       = 0x05
)

// IsFloat reports whether a DWARF base type encoding holds a float.
func IsFloat(enc int) bool {
	return enc == encFloat
}
