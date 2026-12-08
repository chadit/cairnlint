//line linewalk.go:1:1
package dupconstliteral

// lineStage keeps its literal: a //line directive names a production file,
// yet this is still a test file.
func lineStage() string {
	return "stage"
}
