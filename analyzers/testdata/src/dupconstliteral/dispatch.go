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

// dispatchLabels holds a string in every slot.
var dispatchLabels [10]string

// labelSlotNow reports: dispatchWorkers differs by build, yet it only picks
// the slot, and the array alone decides that the slot holds a string.
func labelSlotNow() {
	dispatchLabels[dispatchWorkers] = "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// listSlotReady keeps its literal: outside linux, labelList holds Phases.
func listSlotReady() {
	labelList[dispatchWorkers] = "label-ready"
}

// fillList infers E from both arguments, items through the constraint on S.
func fillList[S ~[]E, E any](items S, value E) {}

// fillReady keeps its literal: outside linux, labelList holds Phases, so E is
// a Phase, which labelReady cannot fill.
func fillReady() {
	fillList(labelList, "label-ready")
}

// countReadyNow reports: dispatchWorkers differs by build, yet it only fills
// a value of a literal that writes out map[string]int, so counts takes string
// keys in every build.
func countReadyNow() int {
	counts := map[string]int{"seen": dispatchWorkers}

	return counts["dispatch-ready"] // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// countMadeNow reports: dispatchWorkers differs by build, yet it only sets
// the capacity, and make returns the map[string]int its first argument names
// in every build.
func countMadeNow() int {
	counts := make(map[string]int, dispatchWorkers)
	counts["label-ready"]++ // want `string literal "label-ready" duplicates constant labelReady`

	return len(counts)
}

// emitPair infers A and B apart, since no constraint ties them together.
func emitPair[A, B any](first A, second B) {}

// emitPairNow reports: dispatchWorkers differs by build, yet it only fills B,
// and Go infers A from the literal alone.
func emitPairNow() {
	emitPair("dispatch-ready", dispatchWorkers) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}
