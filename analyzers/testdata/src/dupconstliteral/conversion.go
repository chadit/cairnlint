package dupconstliteral

import "bytes"

// Status is a typed string, and a conversion to []byte takes its constants.
type Status string

// Ready is a Status, which a string variable cannot take.
const Ready Status = "ready"

// isReadyPayload converts the literal, and []byte(Ready) gives the same bytes.
func isReadyPayload(payload []byte) bool {
	return bytes.Equal(payload, []byte("ready")) // want `string literal "ready" duplicates constant Ready`
}

// isReadyValue keeps its literal: any(Ready) would hold a Status, which never
// equals the string value.
func isReadyValue(value any) bool {
	return value == any("ready")
}

// Label is another string type, and Label(Ready) holds the same Label value.
type Label string

func readyLabel() Label {
	return Label("ready") // want `string literal "ready" duplicates constant Ready`
}

// copyReady passes a string source to copy, which takes any string type.
func copyReady(buf []byte) int {
	return copy(buf, "ready") // want `string literal "ready" duplicates constant Ready`
}

// taskQueued names TaskQueued over the earlier JobQueued, because the
// conversion's own type comes first.
func taskQueued() TaskStatus {
	return TaskStatus("queued") // want `string literal "queued" duplicates constant TaskQueued`
}

// readyLength measures the literal, and len(Ready) gives the same count.
func readyLength() int {
	return len("ready") // want `string literal "ready" duplicates constant Ready`
}

// appendReady spreads the literal into a []byte, and append takes a spread
// string of any string type, so append(buf, Ready...) adds the same bytes.
func appendReady(buf []byte) []byte {
	return append(buf, "ready"...) // want `string literal "ready" duplicates constant Ready`
}

// appendReadyName keeps its literal: a []string takes string elements, and
// Ready is a Status.
func appendReadyName(names []string) []string {
	return append(names, "ready")
}

// printReady passes literals to print and println, which write the text of
// any string type, so println(Ready) prints the same.
func printReady() {
	print("ready")   // want `string literal "ready" duplicates constant Ready`
	println("ready") // want `string literal "ready" duplicates constant Ready`
}

// readyAs converts to a type parameter, and T(Ready) holds the same value for
// every string type T allows.
func readyAs[T ~string]() T {
	return T("ready") // want `string literal "ready" duplicates constant Ready`
}

// readyAsAlias converts through a local alias of T, which is still the type
// parameter, so alias(Ready) holds the same value as T(Ready).
func readyAsAlias[T ~string]() T {
	type alias = T

	return alias("ready") // want `string literal "ready" duplicates constant Ready`
}

// pairTyped is a typed string, and pairUntyped an untyped one.
const (
	pairTyped   string = "pair-typed"
	pairUntyped        = "pair-untyped"
)

// pair takes two values of the type its call infers.
func pair[T any](first, second T) {}

// pairAll takes any number of values of the type its call infers.
func pairAll[T any](values ...T) {}

// pairWithTyped keeps its literals: the calls infer T as any, and a typed
// constant does not match an inferred interface, so pair(value, pairTyped)
// does not compile.
func pairWithTyped(value any) {
	pair(value, "pair-typed")
	pairAll(value, "pair-typed")
}

// pairBox has a generic method that a method expression can call.
type pairBox struct{}

func (pairBox) pair[T any](first, second T) {}

// pairWithMethodExpr keeps its literal: the method expression passes the
// receiver first, and "pair-typed" still fills T, which the call infers as any.
func pairWithMethodExpr(box pairBox, value any) {
	pairBox.pair(box, value, "pair-typed")
}

// pairWithUntyped infers T as any too, and an untyped constant still fits.
func pairWithUntyped(value any) {
	pair(value, "pair-untyped") // want `string literal "pair-untyped" duplicates constant pairUntyped`
}

// pairExplicit names T, so the typed constant converts to any as it would in
// any other call.
func pairExplicit(value any) {
	pair[any](value, "pair-typed") // want `string literal "pair-typed" duplicates constant pairTyped`
}

// pairSlot is generic in its key types, and put in the value it stores.
type pairSlot[A, B any] struct{}

func (pairSlot[A, B]) put[V any](key B, value V) {}

// putTyped's receiver fixes B as string before the call, so pairTyped fits
// the key though put infers V.
func putTyped(slot pairSlot[int, string], value any) {
	slot.put("pair-typed", value) // want `string literal "pair-typed" duplicates constant pairTyped`
}
