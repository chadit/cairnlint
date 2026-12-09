//go:build !linux

package dupconstcomparable

// recName is a string type of its own, and rec holds one outside linux.
type recName string

type rec struct{ Name recName }
