package dupconstliteral

// emitLabel takes a plain string in linux builds, by the file name.
func emitLabel(label string) {
	_ = label
}

func makeSender() func(string) {
	return emitLabel
}
