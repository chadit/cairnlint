//go:build !linux

package dep

// Last and Row's Label are Words outside linux.
var Last Word

type Row struct{ Label Word }
