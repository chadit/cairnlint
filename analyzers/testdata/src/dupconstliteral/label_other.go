//go:build !linux

package dupconstliteral

// label and labelDefault are Phases outside linux.
var label Phase

const labelDefault Phase = "label-default"
