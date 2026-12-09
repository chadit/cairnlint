package dupconstliteral

// shadowRoot is the root that shadowedSpool's local constant extends.
const shadowRoot = "spool"

// shadowedSpool's shadowNext repeats the expression above it, which Go reads
// with the local shadowRoot, so one expression stands for two constants. The
// analyzer has to finish here, and it leaves both literals alone.
func shadowedSpool() []string {
	const (
		shadowRoot = shadowRoot + "/a"
		shadowNext
	)

	return []string{shadowRoot, shadowNext, "spool/a", "spool/a/a"}
}
