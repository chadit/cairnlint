package dupconstliteral

// phaseDone is a string in linux builds and a Phase elsewhere.
const phaseDone = Phase("phase-done")

// donePhase keeps its literal: outside linux, return phaseDone would hand a
// Phase to a string result.
func donePhase() string {
	return "phase-done"
}
