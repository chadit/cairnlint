//go:build !plan9

package dupconstliteral

// spoolDir exists in every build but plan9, by the build line.
const spoolDir = "/var/spool/thaw"

// spoolPath shares a file with spoolDir, so it builds wherever the constant
// does.
func spoolPath() string {
	return "/var/spool/thaw" // want `string literal "/var/spool/thaw" duplicates constant spoolDir`
}
