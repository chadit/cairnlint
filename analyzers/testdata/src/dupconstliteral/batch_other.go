//go:build !linux

package dupconstliteral

import "dupconstliteral/dep"

// platformBatch holds dep.Words outside linux.
type platformBatch interface{ ~[]dep.Word }
