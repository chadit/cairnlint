package dupconstliteral

// The directive below renames lineOnly's position to a production file, yet
// only the test build compiles it.
//line lineuse.go:1:1
const lineOnly = "line-only"
