package testinlineerror

import (
	"errors"
	"fmt"
	"testing"

	"testinlineerror/fakeerrors"
)

var errPastLimit = errors.New("uploaded a part past the manifest limit")

type stubUploader struct {
	upload func(part int) error
}

func newLimitedUploader() stubUploader {
	return stubUploader{
		upload: func(int) error {
			return errors.New("uploaded a part past the manifest limit") // want `inline errors\.New returned in a test`
		},
	}
}

func firstChunk(chunks [][]byte) ([]byte, error) {
	if len(chunks) == 0 {
		return nil, errors.New("part has no chunks") // want `inline errors\.New returned in a test`
	}

	return chunks[0], nil
}

func rawMessage() error {
	return errors.New(`manifest has no parts`) // want `inline errors\.New returned in a test`
}

func (s stubUploader) sentinel() error {
	return errPastLimit
}

func (s stubUploader) wrapped(part int) error {
	return fmt.Errorf("part %d: %w", part, errPastLimit)
}

func (s stubUploader) computed(msg string) error {
	return errors.New(msg)
}

func (s stubUploader) otherPackage() error {
	return fakeerrors.New("uploaded a part past the manifest limit")
}

func parenthesizedCall() error {
	return (errors.New("manifest has no parts")) // want `inline errors\.New returned in a test`
}

func parenthesizedMessage() error {
	return errors.New(("manifest has no parts")) // want `inline errors\.New returned in a test`
}

func TestUploader(t *testing.T) {
	uploader := newLimitedUploader()
	_, chunkErr := firstChunk(nil)
	errs := []error{
		uploader.upload(1), chunkErr, rawMessage(), uploader.sentinel(),
		uploader.wrapped(1), uploader.computed("bad part"), uploader.otherPackage(),
		parenthesizedCall(), parenthesizedMessage(), dotImported(),
	}

	for _, err := range errs {
		if err == nil {
			t.Fatal("expected an error")
		}
	}
}
