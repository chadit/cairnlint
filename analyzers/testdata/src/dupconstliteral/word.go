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

// indexWordName, appendWordName, rangeWordName, and genericWordName keep
// their literals: outside linux an element of dep.Names is a dep.Word, and
// T takes its elements from dep.Names, so wordName fits none of them.
func indexWordName(names dep.Names) {
	names[0] = "word-name"
}

func appendWordName(names dep.Names) dep.Names {
	return append(names, "word-name")
}

func rangeWordName(names dep.Names) bool {
	for _, name := range names {
		if name == "word-name" {
			return true
		}
	}

	return false
}

func genericWordName[T dep.Names]() T {
	return T{"word-name"}
}

func indexWordPending(names dep.Names) {
	names[0] = "word-pending" // want `string literal "word-pending" duplicates constant wordPending`
}

func genericWordPending[T dep.Names]() T {
	return T{"word-pending"} // want `string literal "word-pending" duplicates constant wordPending`
}

// namesFor's result is a dep.Names, so its elements are dep.Words outside
// linux whether a variable holds it or not.
func namesFor() dep.Names {
	return nil
}

func appendResultWordName() dep.Names {
	return append(namesFor(), "word-name")
}

func indexResultWordName() {
	namesFor()[0] = "word-name"
}

// groupsWordName keeps its literal: groups[0] is a dep.Names, so outside
// linux groups[0][0] is a dep.Word, which wordName cannot fill.
func groupsWordName(groups []dep.Names) {
	groups[0][0] = "word-name"
}

func groupsWordPending(groups []dep.Names) {
	groups[0][0] = "word-pending" // want `string literal "word-pending" duplicates constant wordPending`
}

// Batch embeds platformBatch, which holds plain strings in linux builds and
// dep.Words outside linux, so batchWordName keeps its literal.
type Batch interface{ platformBatch }

func batchWordName[T Batch]() T {
	return T{"word-name"}
}

func batchWordPending[T Batch]() T {
	return T{"word-pending"} // want `string literal "word-pending" duplicates constant wordPending`
}

// rangeGroupsWordName keeps its literal: groups[0] is a dep.Names, so outside
// linux each name the range yields is a dep.Word, which wordName cannot fill.
func rangeGroupsWordName(groups []dep.Names) bool {
	for _, name := range groups[0] {
		if name == "word-name" {
			return true
		}
	}

	return false
}

// rowsWordName keeps its literal: the inner literal takes Rows' element type,
// a []dep.Word outside linux, which wordName cannot fill.
func rowsWordName() Rows {
	return Rows{{"word-name"}}
}

func rowsWordPending() Rows {
	return Rows{{"word-pending"}} // want `string literal "word-pending" duplicates constant wordPending`
}

// lookupNoteWordName keeps its literal: outside linux, Lookup takes a
// dep.Note, a string type of its own, which wordName cannot fill.
func lookupNoteWordName(s interface{ Lookup(dep.Note) }) {
	s.Lookup("word-name")
}

func lookupNoteWordPending(s interface{ Lookup(dep.Note) }) {
	s.Lookup("word-pending") // want `string literal "word-pending" duplicates constant wordPending`
}

// noteWordName keeps its literal: outside linux, the element is a dep.Note,
// which wordName cannot fill.
func noteWordName() []dep.Note {
	return []dep.Note{"word-name"}
}

func noteWordPending() []dep.Note {
	return []dep.Note{"word-pending"} // want `string literal "word-pending" duplicates constant wordPending`
}

// countWordName keeps its literal: outside linux, the map key is a dep.Note,
// which wordName cannot fill.
func countWordName(counts map[dep.Note]int) int {
	return counts["word-name"]
}

func countWordPending(counts map[dep.Note]int) int {
	return counts["word-pending"] // want `string literal "word-pending" duplicates constant wordPending`
}
