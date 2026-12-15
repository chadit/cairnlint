package dupconstliteral

// jobReady joins jobPrefix with a literal, and both stay fixed wherever this
// file builds.
const (
	jobPrefix = "job."
	jobReady  = jobPrefix + "ready"
)

// idleState repeats the blank constant's "idle" implicitly.
const (
	_ = "idle"
	idleState
)

// regionSpool reads regionName from names.go, which every build includes.
const regionSpool = regionName + "/spool"

func readyKey() string {
	return "job.ready" // want `string literal "job.ready" duplicates constant jobReady`
}

func idle() string {
	return "idle" // want `string literal "idle" duplicates constant idleState`
}

func regionSpoolDir() string {
	return "lax3/spool" // want `string literal "lax3/spool" duplicates constant regionSpool`
}
