//go:build !linux

package dupconstliteral

// dispatchWorkers is 8 outside linux.
var dispatchWorkers = 8
