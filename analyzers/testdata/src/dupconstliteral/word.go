package dupconstliteral

import "dupconstliteral/dep"

// wordReady is a dep.Word, which is a string in linux builds only, so a
// string slot never takes it.
const wordReady dep.Word = "word-ready"

// readyWordName keeps its literal: outside linux, return wordReady would hand
// a dep.Word to a string result.
func readyWordName() string {
	return "word-ready"
}

// wordName is a string in every build, and wordPending is untyped.
const (
	wordName    string = "word-name"
	wordPending        = "word-pending"
)

// nameWord keeps its literal: outside linux, return wordName would hand a
// string to a dep.Word result. pendingWord reports, since an untyped constant
// fits a dep.Word in every build.
func nameWord() dep.Word {
	return "word-name"
}

func pendingWord() dep.Word {
	return "word-pending" // want `string literal "word-pending" duplicates constant wordPending`
}

func emitWordPending() {
	dep.Emit("word-pending") // want `string literal "word-pending" duplicates constant wordPending`
}

// lastWordName, rowWordName, emitWordName, and namesWordName keep their
// literals: dep declares Last, Row, Emit, and Names in linux-named files, and
// outside linux they take a dep.Word, which wordName cannot fill.
func lastWordName() bool {
	return dep.Last == "word-name"
}

func rowWordName() dep.Row {
	return dep.Row{Label: "word-name"}
}

func emitWordName() {
	dep.Emit("word-name")
}

func namesWordName() dep.Names {
	return dep.Names{"word-name"}
}

// localNames takes dep.Names' elements, so it holds Words outside linux too.
type localNames dep.Names

func localNamesWordName() localNames {
	return localNames{"word-name"}
}

func lastWordPending() bool {
	return dep.Last == "word-pending" // want `string literal "word-pending" duplicates constant wordPending`
}

func rowWordPending() dep.Row {
	return dep.Row{Label: "word-pending"} // want `string literal "word-pending" duplicates constant wordPending`
}

func namesWordPending() dep.Names {
	return dep.Names{"word-pending"} // want `string literal "word-pending" duplicates constant wordPending`
}
