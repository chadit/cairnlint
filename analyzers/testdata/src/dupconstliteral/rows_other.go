//go:build !linux

package dupconstliteral

import "dupconstliteral/dep"

// Rows holds rows of dep.Words outside linux.
type Rows [][]dep.Word
