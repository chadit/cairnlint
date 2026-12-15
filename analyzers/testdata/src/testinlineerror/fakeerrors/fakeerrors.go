package fakeerrors

import "errors"

// New shares errors.New's name so the fixture can check the package match.
func New(text string) error {
	return errors.New(text)
}
