package dupconstliteral

// labelReady is a string in every build.
const labelReady string = "label-ready"

// markReady keeps its literal: outside linux, label = labelReady would store
// a string into a Phase.
func markReady() {
	label = "label-ready"
}

// labelIsReady keeps its literal for the reason markReady does.
func labelIsReady() bool {
	return label == "label-ready"
}

// labelPending is untyped, so it fits label in every build.
const labelPending = "label-pending"

func markPending() {
	label = "label-pending" // want `string literal "label-pending" duplicates constant labelPending`
}
