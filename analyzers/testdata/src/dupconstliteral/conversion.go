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
