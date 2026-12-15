//go:build !dupconstliteral_fixture_off

package dupconstliteral

// spoolDir exists in every build without the dupconstliteral_fixture_off tag.
const spoolDir = "/var/spool/thaw"

// spoolPath shares a file with spoolDir, so it builds wherever the constant
// does.
func spoolPath() string {
	return "/var/spool/thaw" // want `string literal "/var/spool/thaw" duplicates constant spoolDir`
}
