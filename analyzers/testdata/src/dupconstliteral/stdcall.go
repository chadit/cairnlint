package dupconstliteral

import (
	"slices"
	"strings"
)

// Level is a string type every build declares the same way.
type Level string

// levelDebug and contentTypeJSON are typed, and the stdlib calls below take
// their types in every build, so both fit.
const (
	levelDebug      Level  = "level-debug"
	contentTypeJSON string = "application/json"
)

func hasDebug(levels []Level) bool {
	return slices.Contains(levels, "level-debug") // want `string literal "level-debug" duplicates constant levelDebug`
}

func upperJSON() string {
	return strings.ToUpper("application/json") // want `string literal "application/json" duplicates constant contentTypeJSON`
}
