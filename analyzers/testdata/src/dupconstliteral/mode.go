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

// currentDebug keeps its literal: current takes labelDefault's type, a Phase
// outside linux, which cannot be compared with a Mode.
func currentDebug() bool {
	const current = labelDefault

	return current == "mode-debug"
}

// releaseDebug reports: release takes buildMode's type, untyped in every
// build.
func releaseDebug() bool {
	const release = buildMode

	return release == "mode-debug" // want `string literal "mode-debug" duplicates constant modeDebug`
}

// shadowedDebug keeps its literal: current reads the package labelDefault, a
// Phase outside linux. The repeated spec reads that same labelDefault where
// the local one, untyped in every build, is in scope.
func shadowedDebug() bool {
	const (
		labelDefault, current = buildMode, labelDefault
		_, next
	)

	return current == "mode-debug"
}

// shadowedNextDebug reports: next repeats labelDefault where the local one,
// buildMode's value, is in scope.
func shadowedNextDebug() bool {
	const (
		labelDefault, current = buildMode, labelDefault
		_, next
	)

	return next == "mode-debug" // want `string literal "mode-debug" duplicates constant modeDebug`
}
