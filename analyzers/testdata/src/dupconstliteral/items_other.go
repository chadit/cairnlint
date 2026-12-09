//go:build !linux

package dupconstliteral

// buildItems holds Ts outside linux, so a []Mode passed as it fixes T to Mode.
type buildItems[T any] []T

// itemList aliases []T outside linux, so a [][]Mode passed as []itemList[T]
// fixes T to Mode.
type itemList[T any] = []T
