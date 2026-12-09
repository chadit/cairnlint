package dupconstliteral

import (
	"fmt"
	"slices"
)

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

// pairReady and minReady keep their literals: outside linux, T and min's
// result take Phase from label, which labelReady cannot fill.
func pairReady() {
	pair(label, "label-ready")
}

func minReady() {
	_ = min(label, "label-ready")
}

func pairPending() {
	pair(label, "label-pending") // want `string literal "label-pending" duplicates constant labelPending`
}

func maxPending() {
	_ = max(label, "label-pending") // want `string literal "label-pending" duplicates constant labelPending`
}

// tallyReady and sinkReady keep their literals: outside linux, labelTally
// takes Phase keys and labelSink takes a Phase.
func tallyReady(tally labelTally) {
	tally["label-ready"]++
}

func sinkReady(send labelSink) {
	send("label-ready")
}

var readySink labelSink

func sinkFor() labelSink {
	return readySink
}

// sinkForReady keeps its literal: sinkFor builds in every build, yet the
// labelSink it returns takes a Phase outside linux.
func sinkForReady() {
	sinkFor()("label-ready")
}

// sendLiteralReady reports: send takes a string in every build, and reading
// label in its body does not change that.
func sendLiteralReady() {
	send := func(text string) { _ = label }

	send("label-ready") // want `string literal "label-ready" duplicates constant labelReady`
}

// record is labelRec under another name, so its Name is a Phase outside linux
// as well. readyRecord and readyRecordAt keep their literals for the reason
// readyRec does, keyed or by position.
type record labelRec

func readyRecord() record {
	return record{Name: "label-ready"}
}

func readyRecordAt() record {
	return record{"label-ready"}
}

func pendingRecord() record {
	return record{Name: "label-pending"} // want `string literal "label-pending" duplicates constant labelPending`
}

// wrapper embeds labelRec, so its key Name selects the promoted field, a
// Phase outside linux. readyWrapper keeps its literal for the reason readyRec
// does.
type wrapper struct{ labelRec }

func readyWrapper() wrapper {
	return wrapper{Name: "label-ready"}
}

func pendingWrapper() wrapper {
	return wrapper{Name: "label-pending"} // want `string literal "label-pending" duplicates constant labelPending`
}

// names is labelNames under another name, so its elements are Phases outside
// linux as well. readyNames keeps its literal for the reason readyRec does.
type names labelNames

func readyNames() names {
	return names{"label-ready"}
}

func pendingNames() names {
	return names{"label-pending"} // want `string literal "label-pending" duplicates constant labelPending`
}

// titled embeds labelRec beside a Title of its own. Its Name is a Phase
// outside linux, so mixedTitled keeps that literal, while Title is a string
// in every build and takes labelReady.
type titled struct {
	labelRec
	Title string
}

func mixedTitled() titled {
	return titled{
		Name:  "label-ready",
		Title: "label-ready", // want `string literal "label-ready" duplicates constant labelReady`
	}
}

// convertedReady reports: string(label) is a string in every build, whatever
// label is.
func convertedReady() bool {
	return string(label) == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// assertedReady reports: platformValue.(string) is a string in every build,
// whatever type each build declares for platformValue.
func assertedReady() bool {
	return platformValue.(string) == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// sprintedReady reports: fmt.Sprint returns a string in every build, whatever
// label is.
func sprintedReady() bool {
	return fmt.Sprint(label) == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// text returns a string whatever type it infers for v.
func text[T any](v T) string {
	return fmt.Sprint(v)
}

// textReady reports: text's declared result is a string in every build,
// whatever type dispatchWorkers gives T.
func textReady() bool {
	return text(dispatchWorkers) == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// maxReady keeps its literal: slices.Max is generic and returns labelList's
// element type, a Phase outside linux.
func maxReady() bool {
	return slices.Max(labelList) == "label-ready"
}

// keysReady keeps its literal: outside linux, the key is a [1]Phase, which
// labelReady cannot fill.
func keysReady() labelKeys {
	return labelKeys{{"label-ready"}: 1}
}

// labelInputs holds one labelStream per input.
var labelInputs []labelStream

// receivedReady keeps its literal: outside linux, labelInputs[0] carries
// Phases, which labelReady cannot match.
func receivedReady() bool {
	return <-labelInputs[0] == "label-ready"
}

// readyInputs carries plain strings in every build.
var readyInputs []chan string

// receivedReadyNow reports: readyInputs[0] carries strings in every build.
func receivedReadyNow() bool {
	return <-readyInputs[0] == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// labelRefs holds one labelRef per input.
var labelRefs []labelRef

// referencedReady keeps its literal: outside linux, labelRefs[0] points at a
// Phase, which labelReady cannot match.
func referencedReady() bool {
	return *labelRefs[0] == "label-ready"
}

// stringRefs points at plain strings in every build.
var stringRefs []*string

// referencedReadyNow reports: stringRefs[0] points at a string in every build.
func referencedReadyNow() bool {
	return *stringRefs[0] == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// rowReady keeps its literal: row[0] reads through row to a [1]Phase outside
// linux, so the element is a Phase, which labelReady cannot match.
func rowReady(row *labelRow) bool {
	return row[0] == "label-ready"
}

// rowReadyNow reports: row points at a [1]string in every build.
func rowReadyNow(row *[1]string) bool {
	return row[0] == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// rangedRowReady keeps its literal: ranging over row reads through it to a
// [1]Phase outside linux, so value is a Phase, which labelReady cannot match.
func rangedRowReady(row *labelRow) bool {
	for _, value := range row {
		if value == "label-ready" {
			return true
		}
	}

	return false
}

// rangedRowReadyNow reports: row points at a [1]string in every build.
func rangedRowReadyNow(row *[1]string) bool {
	for _, value := range row {
		if value == "label-ready" { // want `string literal "label-ready" duplicates constant labelReady`
			return true
		}
	}

	return false
}
