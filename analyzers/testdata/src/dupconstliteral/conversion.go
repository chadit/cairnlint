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
