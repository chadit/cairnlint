//go:build !linux

package dupconstliteral

// label and labelDefault are Phases outside linux.
var label Phase

const labelDefault Phase = "label-default"

// labelCounts, labelRec, labelList, and pickLabel's result hold Phases
// outside linux.
var labelCounts map[Phase]int

type labelRec struct{ Name Phase }

var labelList []Phase

func pickLabel() Phase {
	return label
}

// labelTally and labelSink take Phases outside linux, and labelNames holds
// them.
type labelTally map[Phase]int

type labelSink func(Phase)

type labelNames []Phase

// labelKeys is keyed by arrays of Phases outside linux.
type labelKeys map[[1]Phase]int

// labelStream carries Phases outside linux.
type labelStream chan Phase

// platformValue holds whatever other builds store in it.
var platformValue any

// labelRef points at a Phase outside linux.
type labelRef *Phase

// labelRow holds one Phase outside linux.
type labelRow [1]Phase

// pickCounted returns a count and a Phase outside linux.
func pickCounted() (int, Phase) {
	return 0, label
}

// boxedLabel returns a pickBox and a Phase outside linux.
func boxedLabel() (pickBox, Phase) {
	return pickBox{}, label
}

// Value returns a Phase outside linux.
func (labelSource) Value() Phase {
	return label
}

// platformValuer's Value returns a Phase outside linux.
type platformValuer interface{ Value() Phase }

// platformEmbed is phaseSource outside linux.
type platformEmbed = phaseSource

// platformValuerAlias is phaseValuer outside linux.
type platformValuerAlias = phaseValuer

// platformRepeatValuer declares no methods outside linux.
type platformRepeatValuer = any

// platformModeListValuer declares no methods outside linux.
type platformModeListValuer = any

// platformLookup is phaseLookup outside linux.
type platformLookup = phaseLookup
