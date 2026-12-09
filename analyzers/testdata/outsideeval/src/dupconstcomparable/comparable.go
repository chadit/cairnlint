package dupconstcomparable

// recReady is a string in every build.
const recReady string = "rec-ready"

// recPending is untyped, so it fits rec's field in every build.
const recPending = "rec-pending"

// The interface field can hold a slice, so comparing two such structs can
// panic. Only rec survives the comparable restriction.
type candidates interface {
	rec | []byte | struct{ Value any }
}

// Outside linux recReady cannot fill the recName field. recPending can.
func readyRec[T interface {
	comparable
	candidates
}]() T {
	return T{"rec-ready"}
}

func pendingRec[T interface {
	candidates
	comparable
}]() T {
	return T{"rec-pending"} // want `string literal "rec-pending" duplicates constant recPending`
}
