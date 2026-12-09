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

// emitWordName keeps its literal: outside linux, dep.Emit takes a dep.Word,
// which wordName cannot fill.
func emitWordName() {
	dep.Emit("word-name")
}

func emitWordPending() {
	dep.Emit("word-pending") // want `string literal "word-pending" duplicates constant wordPending`
}
