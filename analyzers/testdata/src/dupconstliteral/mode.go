package dupconstliteral

// Mode is a string type of its own in every build.
type Mode string

const (
	modeDebug Mode = "mode-debug"
	buildMode      = "mode-release"
)

// debugBuild compares two untyped constants, so the literal stays untyped and
// buildMode takes type Mode when modeDebug replaces it.
func debugBuild() bool {
	return buildMode == "mode-debug" // want `string literal "mode-debug" duplicates constant modeDebug`
}

// defaultDebug keeps its literal: outside linux, labelDefault is a Phase,
// which cannot be compared with a Mode.
func defaultDebug() bool {
	return labelDefault == "mode-debug"
}
