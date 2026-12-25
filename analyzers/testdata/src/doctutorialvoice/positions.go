// Here we cover the comments outside top-level declaration docs. // want `tutorial voice in comment: "Here we" opens the sentence`
package doctutorialvoice

// options holds a reported phrase in each field comment position.
type options struct {
	// Lets callers skip validation. // want `tutorial voice in comment: "Lets callers" opens the sentence`
	skip bool

	limit int // Use this to cap the batch. // want `tutorial voice in comment: "Use this to" opens the sentence`
}

// closer holds a reported phrase in an interface method doc.
type closer interface {
	// Allows you to release the handle early. // want `tutorial voice in comment: "Allows you to" opens the sentence`
	close()
}

type (
	// Lets tests swap the clock. // want `tutorial voice in comment: "Lets tests" opens the sentence`
	clock int

	// ticker has a doc that stays quiet.
	ticker int
)

var (
	// Here you find the default options. // want `tutorial voice in comment: "Here you" opens the sentence`
	defaults options

	// fallback has a doc that stays quiet.
	fallback options
)

const (
	// Just pass in a larger value for slow disks. // want `tutorial voice in comment: "Just pass in" opens the sentence`
	retries = 3

	// backoff has a doc that stays quiet.
	backoff = 2
)

// lookup holds the inline positions.
func lookup(table []int) int {
	// Simply call it twice. // want `tutorial voice in comment: "Simply call" opens the sentence`
	first := table[0]

	// The table is sorted. Here we rely on that order. // want `tutorial voice in comment: "Here we" opens the sentence`
	last := table[len(table)-1]

	// The table is never empty.
	// Here we rely on the caller for that. // want `tutorial voice in comment: "Here we" opens the sentence`
	return last - first
}

// Here we count the entries. // want `tutorial voice in doc comment`
func countEntries(table []int) int { return len(table) }

// Lets callers name a table. // want `tutorial voice in doc comment`
type tableName string

// Use this to reach the shared table. // want `tutorial voice in doc comment`
var sharedTable []int

// listener has field docs that open with a bare "Lets", which is not listed.
type listener struct {
	// Lets the kernel pick a free port when zero.
	port int

	// Lets a 206 carry a Content-Range that disagrees with the request.
	mismatch bool
}

// midSentence has inline comments with a listed phrase inside a sentence.
func midSentence() int {
	// OpenBSD apparently lets you override the location of resolv.conf
	total := 1

	// example, drivers might use this to make sure that
	total++

	// On 32-bit systems, here we need to implement that same logic in 32-bit math,
	total++

	return total
}

// skippedBlocks has field docs whose phrases sit in blocks that are not prose.
type skippedBlocks struct {
	// steps runs in this order:
	//   - Here we open the file.
	//   - Here we read the header.
	steps int

	// sample prints this text:
	//
	//	Here we go.
	sample int

	// legacy holds the old limit.
	//
	// Deprecated: the old limit is frozen.
	// Use this to read old files only.
	legacy int
}

// blockComment has an inline block comment, whose lines are not read.
func blockComment() int {
	/* Here we return a fixed value. */
	return 1
}

// lowercaseOpener has an inline comment that opens with a lowercase phrase.
func lowercaseOpener() int {
	// here we return a fixed value
	return 1
}
