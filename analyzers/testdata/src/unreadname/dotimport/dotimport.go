// Package dotimport is read by an external test package that dot-imports it.
package dotimport

// testHook runs inside Run when a test sets it.
var testHook func()

// Run calls the hook a test set.
func Run() {
	if testHook != nil {
		testHook()
	}
}
