package dupconstliteral

// buildMapper is func(A) A in linux builds, by the file name, so a generic
// function passed as it ties only A.
type buildMapper[A, B any] func(A) A
