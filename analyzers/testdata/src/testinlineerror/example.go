package testinlineerror

import "errors"

// Production files are left to err113.
func checkManifest(parts []string) error {
	if len(parts) == 0 {
		return errors.New("manifest has no parts")
	}

	return nil
}
