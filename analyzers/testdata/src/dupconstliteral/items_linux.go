package dupconstliteral

// buildItems holds Modes in linux builds, by the file name, whatever T is, so
// a []Mode passed as it ties nothing to T.
type buildItems[T any] []Mode
