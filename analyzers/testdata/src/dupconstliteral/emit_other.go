//go:build !linux

package dupconstliteral

// emitLabel takes a Phase outside linux.
func emitLabel(label Phase) {
	_ = label
}

func makeSender() func(Phase) {
	return emitLabel
}
