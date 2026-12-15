package dupconstliteral

import "net/http"

// Labels stands in for prometheus.Labels.
type Labels map[string]string

// Operation is a typed string, and its constants count as well.
type Operation string

const (
	labelStage      = "stage"
	labelOperation  = "operation"
	operationThaw   = "thaw"
	operationFreeze = "freeze"
	statusPending   = "pending"
	httpPackage     = "net/http"
	tagStatus       = `json:"status"`
	thawLength      = len("thaw")
)

// OperationResize is a typed constant.
const OperationResize Operation = "resize"

// defaultOperation is a package-level var initializer.
var defaultOperation = "thaw" // want `string literal "thaw" duplicates constant operationThaw`

// thawLabels is the review case that motivated the analyzer.
func thawLabels(stage string) Labels {
	labels := Labels{labelStage: stage, labelOperation: "thaw"} // want `string literal "thaw" duplicates constant operationThaw`

	return labels
}

func elements(extra string) []string {
	return []string{extra, "freeze"} // want `string literal "freeze" duplicates constant operationFreeze`
}

func assigned(cold bool) string {
	op := "thaw" // want `string literal "thaw" duplicates constant operationThaw`
	if cold {
		op = ("freeze") // want `string literal "freeze" duplicates constant operationFreeze`
	}

	return op
}

func called(seen map[string]int) Operation {
	delete(seen, "thaw") // want `string literal "thaw" duplicates constant operationThaw`

	return Operation("resize") // want `string literal "resize" duplicates constant OperationResize`
}

func compared(op string) bool {
	if op == "thaw" { // want `string literal "thaw" duplicates constant operationThaw`
		return true
	}

	return "freeze" != op // want `string literal "freeze" duplicates constant operationFreeze`
}

func switched(op string) int {
	switch op {
	case "thaw": // want `string literal "thaw" duplicates constant operationThaw`
		return len(op)
	case "melt":
		return -len(op)
	}

	return 0
}

func returned(cold bool) string {
	if cold {
		return "freeze" // want `string literal "freeze" duplicates constant operationFreeze`
	}

	return defaultOperation
}

func indexed(counts map[string]int) int {
	counts["thaw"]++ // want `string literal "thaw" duplicates constant operationThaw`

	return counts["melt"]
}

// region repeats a constant that names.go declares.
func region(override string) string {
	if override != "" {
		return override
	}

	return "lax3" // want `string literal "lax3" duplicates constant regionName`
}

func enclosingBlock(cold bool) string {
	const enclosedValue = "enclosed"
	if cold {
		return "enclosed" // want `string literal "enclosed" duplicates constant enclosedValue`
	}

	return enclosedValue
}

// innermostFirst picks the local constant over the package one with the
// same value.
func innermostFirst(cold bool) string {
	const localThaw = "thaw"
	if cold {
		return localThaw
	}

	return "thaw" // want `string literal "thaw" duplicates constant localThaw`
}

// pendingQuery holds the status inside longer SQL text, which is not a
// duplicate of statusPending.
func pendingQuery(limit int) (string, int) {
	query := "SELECT id FROM jobs WHERE status = 'pending' LIMIT ?"

	return query, limit
}

// row carries a struct tag equal to tagStatus.
type row struct {
	Status string `json:"status"`
}

// isGet compares with a value net/http names as MethodGet, a constant of
// another package.
func isGet(req *http.Request) bool {
	return req.Method == "GET"
}

func localConst(extra int) int {
	const thawSize = len("thaw")

	return thawSize + extra
}

func shadowed(extra string) []string {
	operationFreeze := extra

	return []string{operationFreeze, "freeze"}
}

func lateLocal(extra string) string {
	early := "late"

	const lateValue = "late"

	return early + lateValue + extra
}

func siblingBlock(cold bool) string {
	if cold {
		const siblingValue = "sibling"

		return siblingValue
	}

	return "sibling"
}

func joined(suffix string) string {
	return "thaw" + suffix
}

func mapKey(stage string) Labels {
	return Labels{"stage": stage}
}

// fixtureName returns text that only a test file names as a constant.
func fixtureName(prefix string) string {
	name := "fixture-only"

	return prefix + name
}

// suffixJSON is joined onto a name with +=.
const suffixJSON = ".json"

func withSuffix(name string) string {
	name += ".json" // want `string literal ".json" duplicates constant suffixJSON`

	return name
}

// JobStatus and TaskStatus are typed strings that share a value.
type (
	JobStatus  string
	TaskStatus string
)

// JobQueued comes first, but only a TaskStatus constant can replace a
// literal compared with a TaskStatus.
const (
	JobQueued  JobStatus  = "queued"
	TaskQueued TaskStatus = "queued"
)

func isQueued(status TaskStatus) bool {
	return status == "queued" // want `string literal "queued" duplicates constant TaskQueued`
}

// resizeLabel keeps its literal: OperationResize is an Operation, which a
// string variable cannot take.
var resizeLabel string = "resize"

// inferredResize keeps its literal: OperationResize would make label an
// Operation.
func inferredResize(prefix string) string {
	label := "resize"

	return prefix + label + resizeLabel
}

// shellPath and spoolRoot repeat constants that a build constraint limits to
// some builds, so the builds without them still need the literals.
func shellPath() string {
	return "/bin/bash"
}

func spoolRoot() string {
	return "/var/spool/thaw"
}
