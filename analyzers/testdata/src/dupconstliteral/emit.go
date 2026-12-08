package dupconstliteral

// emitted is a string in every build.
const emitted string = "emitted"

// emitDone keeps its literal: outside linux, emitLabel takes a Phase, which
// emitted cannot fill.
func emitDone() {
	emitLabel("emitted")
}

// emitPending is untyped, so it fits emitLabel's parameter in every build.
const emitPending = "emit-pending"

func emitWaiting() {
	emitLabel("emit-pending") // want `string literal "emit-pending" duplicates constant emitPending`
}
