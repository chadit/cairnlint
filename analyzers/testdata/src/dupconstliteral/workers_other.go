//go:build !linux

package dupconstliteral

// dispatchWorkers is 8 outside linux.
var dispatchWorkers = 8

// dispatchBox is declared per build, a pickBox in each.
var dispatchBox pickBox
