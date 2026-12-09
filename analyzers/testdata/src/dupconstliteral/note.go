package dupconstliteral

// noteReady is a string in every build.
const noteReady string = "note-ready"

// readyNote keeps its literal: outside linux, return noteReady would hand a
// string to a Note result.
func readyNote() Note {
	return "note-ready"
}

// noteDefault keeps its literal for the reason readyNote does.
var noteDefault Note = "note-ready"

// notePending is untyped, so it fits a Note result in every build.
const notePending = "note-pending"

func pendingNote() Note {
	return "note-pending" // want `string literal "note-pending" duplicates constant notePending`
}

// noteResults keeps its first two literals for the reason readyNote does,
// and its third reports, since name is a string in every build.
func noteResults() (first, second Note, name string) {
	return "note-ready", "note-ready", "note-ready" // want `string literal "note-ready" duplicates constant noteReady`
}

// noteFromName reports inside its function literal: the literal returns a
// string in every build, whatever noteFromName itself returns.
func noteFromName() Note {
	name := func() string {
		return "note-ready" // want `string literal "note-ready" duplicates constant noteReady`
	}

	return Note(name())
}

// keepNote takes a Note and a string in every build, though Note differs.
func keepNote(note Note, name string) {}

// noteHolder holds a Note and a string in every build.
type noteHolder struct {
	note Note
	name string
}

// keepReady keeps each literal that fills a Note parameter, element, field,
// or map key: outside linux, noteReady would hand that Note a string. The
// literals filling a string, and an untyped constant, still report.
func keepReady(counts map[Note]int, notes []Note) ([]Note, map[string]Note, noteHolder) {
	keepNote("note-ready", "note-ready") // want `string literal "note-ready" duplicates constant noteReady`
	keepNote("note-pending", "")         // want `string literal "note-pending" duplicates constant notePending`
	counts["note-ready"]++
	delete(counts, "note-ready")
	notes = append(notes, "note-ready")
	_ = noteHolder{"note-ready", "note-ready"} // want `string literal "note-ready" duplicates constant noteReady`

	return []Note{"note-ready"}, map[string]Note{"ready": "note-ready"}, noteHolder{note: "note-ready", name: "note-ready"} // want `string literal "note-ready" duplicates constant noteReady`
}

// noteBatch keeps its literal: T's elements are Notes, which noteReady does
// not fit outside linux. nameBatch reports, since its elements are strings in
// every build.
func noteBatch[T ~[]Note]() T {
	return T{"note-ready"}
}

func nameBatch[T ~[]string]() T {
	return T{"note-ready"} // want `string literal "note-ready" duplicates constant noteReady`
}

// noteCount keeps its literal: M's keys are Notes, which noteReady does not
// fit outside linux. nameCount reports, since its keys are strings in every
// build.
func noteCount[M ~map[Note]int](counts M) {
	counts["note-ready"]++
}

func nameCount[M ~map[string]int](counts M) {
	counts["note-ready"]++ // want `string literal "note-ready" duplicates constant noteReady`
}

// notesOrInts and notesOrBytes share only ~[]Note, so sharedNoteBatch's T
// holds Notes and keeps its literal for the reason noteBatch does. The
// string-element pair leaves T holding strings, so sharedNameBatch reports.
type notesOrInts interface{ ~[]Note | ~[]int }

type notesOrBytes interface{ ~[]Note | ~[]byte }

func sharedNoteBatch[T interface {
	notesOrInts
	notesOrBytes
}]() T {
	return T{"note-ready"}
}

type namesOrInts interface{ ~[]string | ~[]int }

type namesOrBytes interface{ ~[]string | ~[]byte }

func sharedNameBatch[T interface {
	namesOrInts
	namesOrBytes
}]() T {
	return T{"note-ready"} // want `string literal "note-ready" duplicates constant noteReady`
}
