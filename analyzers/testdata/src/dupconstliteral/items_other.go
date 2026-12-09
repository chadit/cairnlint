//go:build !linux

package dupconstliteral

// buildItems holds Ts outside linux, so a []Mode passed as it fixes T to Mode.
type buildItems[T any] []T
