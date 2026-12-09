package dupconstliteral

// textRow and phaseRow both declare Value, so payloadRow reaches a Value
// through payload whichever struct a build picks.
type textRow struct{ Value string }

type phaseRow struct{ Value Phase }

type payloadRow struct{ payload }

// payloadValue keeps its literal: outside linux, row.Value is a phaseRow's
// Phase, which labelReady cannot fill.
func payloadValue() payloadRow {
	var row payloadRow

	row.Value = "label-ready"

	return row
}

// payloadPointer keeps its literal for the reason payloadValue does: row
// points at a payload, whose Value is a Phase outside linux.
func payloadPointer(row *payload) {
	row.Value = "label-ready"
}
