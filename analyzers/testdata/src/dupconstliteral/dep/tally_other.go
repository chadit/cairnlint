//go:build !linux

package dep

// Tally is an int64 outside linux.
type Tally int64
