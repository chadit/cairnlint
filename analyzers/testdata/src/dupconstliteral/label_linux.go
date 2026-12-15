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

// labelTally and labelSink take plain strings in linux builds, and labelNames
// holds them.
type labelTally map[string]int

type labelSink func(string)

type labelNames []string

// labelKeys is keyed by arrays of plain strings in linux builds.
type labelKeys map[[1]string]int

// labelStream carries plain strings in linux builds.
type labelStream chan string

// platformValue holds whatever linux builds store in it.
var platformValue any

// labelRef points at a plain string in linux builds.
type labelRef *string

// labelRow holds one plain string in linux builds.
type labelRow [1]string

// pickCounted returns a count and a plain string in linux builds.
func pickCounted() (int, string) {
	return 0, label
}

// boxedLabel returns a pickBox and a plain string in linux builds.
func boxedLabel() (pickBox, string) {
	return pickBox{}, label
}

// Value returns a plain string in linux builds.
func (labelSource) Value() string {
	return label
}

// platformValuer's Value returns a plain string in linux builds.
type platformValuer interface{ Value() string }

// platformEmbed is stringSource in linux builds.
type platformEmbed = stringSource

// platformValuerAlias is stringValuer in linux builds.
type platformValuerAlias = stringValuer

// platformRepeatValuer repeats stringValuer's Value in linux builds.
type platformRepeatValuer = stringValuer

// platformModeListValuer repeats listValuer's Value in linux builds, where
// itemList[string] is []Mode.
type platformModeListValuer = interface{ Value() []Mode }

// platformLookup is stringLookup in linux builds.
type platformLookup = stringLookup
