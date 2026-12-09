package dupconstliteral

import "dupconstliteral/dep"

// localCode adds or joins wherever dep.Code does.
type localCode dep.Code

// + adds integers and joins strings, so codeSum and localCodeSum are "a"
// where dep.Code is an int32 and "01" where it is a string.
const (
	codeSum      = string(dep.Code('0') + dep.Code('1'))
	localCodeSum = string(localCode('0') + localCode('1'))
)

// isCodeSum and isLocalCodeSum keep their literals: outside linux, the
// constants hold "01".
func isCodeSum(mark string) bool {
	return mark == "a"
}

func isLocalCodeSum(mark string) bool {
	return mark == "a"
}
