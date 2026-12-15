package dupconstliteral

// buildItems holds Modes in linux builds, by the file name, whatever T is, so
// a []Mode passed as it ties nothing to T.
type buildItems[T any] []Mode

// itemList aliases []Mode in linux builds, by the file name, so unification
// sees through it and a [][]Mode passed as []itemList[T] ties nothing to T.
type itemList[T any] = []Mode
