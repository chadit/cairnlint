package dupconstliteral

// platformBatch holds plain strings in linux builds, by the file name.
type platformBatch interface{ ~[]string }
