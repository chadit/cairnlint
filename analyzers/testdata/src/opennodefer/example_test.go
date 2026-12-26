package opennodefer_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"

	"opennodefer/require"
)

// closeFile is a helper that a Cleanup hands the file to.
func closeFile(t *testing.T, file *os.File) {
	t.Helper()

	if err := file.Close(); err != nil {
		t.Error(err)
	}
}

// Flagged: a t.Fatalf before the Close leaks the file, with the full test message.
func TestCloseJoinedAfterRead(t *testing.T) {
	var compressed bytes.Buffer

	rawFile, err := os.Open("testdata/image") // want `^rawFile is opened with os\.Open and closed without defer, so a return or panic before the Close leaks it; add defer rawFile\.Close\(\) after the error check, or close it in t\.Cleanup$`
	if err != nil {
		t.Fatalf("open the image: %v", err)
	}

	_, copyErr := io.Copy(&compressed, rawFile)
	if err = errors.Join(copyErr, rawFile.Close()); err != nil {
		t.Fatal(err)
	}
}

// Flagged: a require call checks the error, and the file is read before the Close.
func TestCloseAfterRequire(t *testing.T) {
	existing, err := os.Open("testdata/image.gz") // want `existing is opened with os\.Open`
	require.NoError(t, err)

	_, err = io.ReadAll(existing)
	require.NoError(t, err)
	require.NoError(t, existing.Close())
}

// Flagged: the loop advice comes first, since a t.Cleanup would hold every file as well.
func TestCloseInLoop(t *testing.T) {
	for _, path := range []string{"testdata/a", "testdata/b"} {
		f, err := os.Open(path) // want `move the loop body into a function that defers f\.Close\(\)$`
		require.NoError(t, err)

		_, err = f.Stat()
		f.Close()
		require.NoError(t, err)
	}
}

// Flagged: the Cleanup runs the open and the Close together.
func TestOpenInCleanup(t *testing.T) {
	t.Cleanup(func() {
		f, err := os.Open("testdata/image") // want `f is opened with os\.Open`
		if err != nil {
			return
		}

		_, _ = io.ReadAll(f)
		_ = f.Close()
	})
}

// Flagged: only the second open. The defer sits in the same closure, but it holds the first file.
func TestReopenedInSubtest(t *testing.T) {
	t.Run("reopened", func(t *testing.T) {
		f, err := os.Open("testdata/image")
		require.NoError(t, err)
		defer f.Close()

		f, err = os.Open("testdata/image") // want `f is opened with os\.Open`
		require.NoError(t, err)

		_, err = io.ReadAll(f)
		require.NoError(t, err)
		require.NoError(t, f.Close())
	})
}

// Not flagged: a Cleanup closure closes the file.
func TestCleanupClosure(t *testing.T) {
	f, err := os.Open("testdata/image")
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })

	_, err = io.ReadAll(f)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// Not flagged: a Cleanup passes the file to a helper.
func TestCleanupHelper(t *testing.T) {
	f, err := os.Open("testdata/image")
	require.NoError(t, err)
	t.Cleanup(func() { closeFile(t, f) })

	_, err = io.ReadAll(f)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// Not flagged: opening is the whole operation, with a require call as the error check.
func TestOpenIsWholeOperation(t *testing.T) {
	f, err := os.Open("testdata/image")
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// cleanup captures the file so an early test failure still leaves a way to close it.
func cleanup(file *os.File) func() {
	return func() { _ = file.Close() }
}

func TestCleanupWithReturnedFunction(t *testing.T) {
	f, err := os.Open("testdata/image")
	require.NoError(t, err)
	t.Cleanup(cleanup(f))

	_, err = io.ReadAll(f)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

func TestDeferWithReturnedFunction(t *testing.T) {
	f, err := os.Open("testdata/image")
	require.NoError(t, err)
	defer cleanup(f)()

	_, err = io.ReadAll(f)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}
