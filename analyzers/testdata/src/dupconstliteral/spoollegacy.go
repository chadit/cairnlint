//go:build !dupconstliteral_fixture_off
// +build !dupconstliteral_fixture_off

package dupconstliteral

// spoolLock repeats spoolDir. The go command reads only the //go:build line
// when a file has one, so this file builds wherever spool.go does.
func spoolLock() string {
	return "/var/spool/thaw" // want `string literal "/var/spool/thaw" duplicates constant spoolDir`
}
