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

// labelState keeps its case literal: outside linux, case labelReady would
// compare a string with a Phase.
func labelState() int {
	switch label {
	case "label-ready":
		return 1
	default:
		return 0
	}
}

func pendingState() int {
	switch label {
	case "label-pending": // want `string literal "label-pending" duplicates constant labelPending`
		return 1
	default:
		return 0
	}
}

// countReady keeps its literal: outside linux, labelCounts takes Phase keys.
func countReady() {
	labelCounts["label-ready"]++
}

func countPending() {
	labelCounts["label-pending"]++ // want `string literal "label-pending" duplicates constant labelPending`
}

// readyRec, readyRecs, and readyRefs keep their literals: outside linux,
// Name is a Phase. The last two elide the element type.
func readyRec() labelRec {
	return labelRec{Name: "label-ready"}
}

func readyRecs() []labelRec {
	return []labelRec{{Name: "label-ready"}}
}

func readyRefs() []*labelRec {
	return []*labelRec{{Name: "label-ready"}}
}

func pendingRec() labelRec {
	return labelRec{Name: "label-pending"} // want `string literal "label-pending" duplicates constant labelPending`
}

// pickedReady, pickedVarReady, and listedReady keep their literals: picked
// and listed take their types from pickLabel and labelList, Phases outside
// linux.
func pickedReady() bool {
	picked := pickLabel()

	return picked == "label-ready"
}

func pickedVarReady() bool {
	var picked = pickLabel()

	return picked != "label-ready"
}

func listedReady() bool {
	for _, listed := range labelList {
		if listed == "label-ready" {
			return true
		}
	}

	return false
}

func pickedPending() bool {
	picked := pickLabel()

	return picked == "label-pending" // want `string literal "label-pending" duplicates constant labelPending`
}

// dropReady and addReady keep their literals: outside linux, labelCounts
// takes Phase keys and labelList holds Phases.
func dropReady() {
	delete(labelCounts, "label-ready")
}

func addReady() {
	labelList = append(labelList, "label-ready")
}

func dropPending() {
	delete(labelCounts, "label-pending") // want `string literal "label-pending" duplicates constant labelPending`
}

func addPending() {
	labelList = append(labelList, "label-pending") // want `string literal "label-pending" duplicates constant labelPending`
}
