package dupconstliteral

// lineMode keeps its literal: lineOnly sits in a test file, though a //line
// directive gives it this file's name.
func lineMode() string {
	return "line-only"
}
