package dupconstliteral

// isCgoName keeps its literal: a build with cgo off has no cgoName.
func isCgoName(name string) bool {
	return name == "cgo-only"
}
