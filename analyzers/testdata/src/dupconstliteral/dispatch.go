package dupconstliteral

// dispatchReady is a string in every build.
const dispatchReady string = "dispatch-ready"

// dispatch infers T from value alone, since workers has a concrete type.
func dispatch[T any](value T, workers int) {}

// dispatchNow reports: dispatchWorkers differs by build, yet it fills an int
// parameter, so it cannot change the T the call infers from the literal.
func dispatchNow() {
	dispatch("dispatch-ready", dispatchWorkers) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// fillList infers E from both arguments, items through the constraint on S.
func fillList[S ~[]E, E any](items S, value E) {}

// fillReady keeps its literal: outside linux, labelList holds Phases, so E is
// a Phase, which labelReady cannot fill.
func fillReady() {
	fillList(labelList, "label-ready")
}
