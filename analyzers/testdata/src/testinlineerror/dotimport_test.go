package testinlineerror

import . "errors"

func dotImported() error {
	return New("manifest has no parts") // want `inline errors\.New returned in a test`
}
