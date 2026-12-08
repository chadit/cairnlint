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
