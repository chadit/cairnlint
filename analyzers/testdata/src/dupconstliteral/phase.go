package dupconstliteral

// phaseDone is a string in linux builds and a Phase elsewhere.
const phaseDone = Phase("phase-done")

// donePhase keeps its literal: outside linux, return phaseDone would hand a
// Phase to a string result.
func donePhase() string {
	return "phase-done"
}

// phaseReady takes Phase from its spec instead of a conversion, and
// readyPhase repeats both the type and the value implicitly.
const (
	phaseReady Phase = "phase-ready"
	readyPhase
)

// readyName keeps its literal for the reason donePhase does.
func readyName() string {
	return "phase-ready"
}

// phaseStarted is a string in every build.
const phaseStarted string = "phase-started"

// startedPhase keeps its literal: outside linux, return phaseStarted would
// hand a string to a Phase result.
func startedPhase() Phase {
	return "phase-started"
}

// phaseStopped is untyped, so it fits a Phase result in every build.
const phaseStopped = "phase-stopped"

func stoppedPhase() Phase {
	return "phase-stopped" // want `string literal "phase-stopped" duplicates constant phaseStopped`
}
