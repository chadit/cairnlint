package dupconstliteral

// label is a plain string in linux builds, by the file name, and
// labelDefault is untyped there.
var label string

const labelDefault = "label-default"

// labelCounts, labelRec, labelList, and pickLabel's result hold plain
// strings in linux builds.
var labelCounts map[string]int

type labelRec struct{ Name string }

var labelList []string

func pickLabel() string {
	return label
}
