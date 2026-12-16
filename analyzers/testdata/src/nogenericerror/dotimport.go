package nogenericerror

import . "errors"

// Flagged: a dot-imported New and a parenthesized message are the same vague errors.New call.
func dotImportedErrors() {
	_ = New("failed")    // want `error message "failed" is too vague`
	_ = New(("invalid")) // want `error message "invalid" is too vague`
}
