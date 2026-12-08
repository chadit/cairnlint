//go:build !dupconstliteral_fixture_off

package dupconstliteral

import "path/filepath"

// inSpool carries the same build line as spool.go, so the two files always
// build together and spoolDir can replace the literal.
func inSpool(path string) bool {
	return filepath.Dir(path) == "/var/spool/thaw" // want `string literal "/var/spool/thaw" duplicates constant spoolDir`
}
