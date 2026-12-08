package dupconstliteral

// RunState builds everywhere, but it aliases Phase, so runStateReady is a
// string in linux builds and a Phase elsewhere.
type RunState = Phase

const runStateReady RunState = "run-state-ready"

// runStateName keeps its literal: outside linux, return runStateReady would
// hand a Phase to a string result.
func runStateName() string {
	return "run-state-ready"
}
