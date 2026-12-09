//go:build !linux

package dupconstliteral

// buildMapper is func(A) B outside linux, so a generic function passed as it
// can tie A to B.
type buildMapper[A, B any] func(A) B
