package skippedclose_test

import (
	"io"
	"net"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	. "github.com/stretchr/testify/require"
)

// download opens the stored body of key.
func download(key string) (io.ReadCloser, error) { return os.Open(key) }

// size counts the bytes left in reader, which stays open.
func size(reader io.Reader) int {
	stored, _ := io.ReadAll(reader)

	return len(stored)
}

// wrapped gets the methods of testing.T by embedding it.
type wrapped struct{ *testing.T }

// Flagged: the shape a review found, with the full test message.
func TestDownload(t *testing.T) {
	reader, err := download("key") // want `^reader is closed by a plain Close that the t\.Fatalf on line 35 can skip, which leaks it; add defer reader\.Close\(\) after the error check, or close it in t\.Cleanup$`
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	stored, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	if string(stored) != "body" {
		t.Fatalf("stored %q", stored)
	}

	if err = reader.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// Flagged: Fatal, FailNow, and the three Skip methods end the test as well.
func TestHaltingMethods(t *testing.T) {
	first, err := download("first") // want `the t\.Fatal on line 55 can skip`
	if err != nil {
		t.Fatal(err)
	}

	if testing.Short() {
		t.Fatal("first")
	}

	first.Close()

	second, err := download("second") // want `the t\.FailNow on line 66 can skip`
	if err != nil {
		t.Fatal(err)
	}

	if testing.Short() {
		t.FailNow()
	}

	second.Close()

	third, err := download("third") // want `the t\.Skip on line 77 can skip`
	if err != nil {
		t.Fatal(err)
	}

	if testing.Short() {
		t.Skip("third")
	}

	third.Close()

	fourth, err := download("fourth") // want `the t\.Skipf on line 88 can skip`
	if err != nil {
		t.Fatal(err)
	}

	if testing.Short() {
		t.Skipf("%s", "fourth")
	}

	fourth.Close()

	fifth, err := download("fifth") // want `the t\.SkipNow on line 99 can skip`
	if err != nil {
		t.Fatal(err)
	}

	if testing.Short() {
		t.SkipNow()
	}

	fifth.Close()
}

// Flagged: the embedded testing.T promotes Fatal to the type around it.
func TestPromotedFatal(t *testing.T) {
	suite := wrapped{t}

	reader, err := download("key") // want `the suite\.Fatal on line 115 can skip`
	if err != nil {
		suite.Fatal(err)
	}

	if testing.Short() {
		suite.Fatal("short")
	}

	reader.Close()
}

// Flagged: only the first path closes the reader, since the test ends there.
func TestClosedBeforeFatal(t *testing.T) {
	reader, err := download("key") // want `the t\.Fatal on line 134 can skip`
	if err != nil {
		t.Fatal(err)
	}

	if testing.Short() {
		reader.Close()
		t.Fatal("short")
	}

	if testing.Verbose() {
		t.Fatal("verbose")
	}

	reader.Close()
}

// Flagged: the second check is about the read, though it reuses err.
func TestRequireAfterRead(t *testing.T) {
	reader, err := download("key") // want `the require\.NoError on line 146 can skip`
	require.NoError(t, err)

	_, err = io.ReadAll(reader)
	require.NoError(t, err)

	reader.Close()
}

// Flagged: a method of Assertions ends the test too, and require.New does not.
func TestRequireMethod(t *testing.T) {
	reader, err := download("key") // want `the checks\.Len on line 159 can skip`
	require.NoError(t, err)

	checks := require.New(t)

	stored, _ := io.ReadAll(reader)
	checks.Len(string(stored), 4)

	reader.Close()
}

// Flagged: each check reads the open value, so it can fail while the value is open.
func TestRequireReadsValue(t *testing.T) {
	first, err := download("first") // want `the require\.Equal on line 168 can skip`
	require.NoError(t, err)
	require.Equal(t, io.NopCloser(nil), first)

	first.Close()

	second, err := download("second") // want `the require\.Equal on line 174 can skip`
	require.NoError(t, err)
	require.Equal(t, 4, size(second))

	second.Close()
}

// Flagged: a dot import hides the package name, not the check.
func TestDotImportedCheck(t *testing.T) {
	reader, err := download("key") // want `the NoError on line 185 can skip`
	NoError(t, err)

	_, err = io.ReadAll(reader)
	NoError(t, err)

	reader.Close()
}

// Not flagged: both checks only fail when nothing was opened.
func TestRequireOpen(t *testing.T) {
	reader, err := download("key")
	require.NoError(t, err)
	require.NotNil(t, reader)

	reader.Close()
}

// A failed write closes the connection before NoError can end the test.
func TestRequireAfterWriteCleanup(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80")
	require.NoError(t, err)

	for _, chunk := range []string{"first", "second"} {
		_, err = conn.Write([]byte(chunk))
		if err != nil {
			conn.Close()

			break
		}
	}

	require.NoError(t, err)
	conn.Close()
}

// Not flagged: each return only runs after a check that the open failed.
func TestRequireError(t *testing.T) {
	first, err := download("first")
	if testing.Short() {
		require.Error(t, err)

		return
	}

	require.NoError(t, err)
	first.Close()

	second, err := download("second")
	if testing.Short() {
		require.EqualError(t, err, "missing")

		return
	}

	require.NoError(t, err)
	second.Close()
}

// Not flagged: require.New checks nothing.
func TestRequireNew(t *testing.T) {
	reader, err := download("key")
	if err != nil {
		t.Fatal(err)
	}

	checks := require.New(t)

	reader.Close()
	checks.Len("body", 4)
}

// Not flagged: the Cleanup closes the reader.
func TestCleanup(t *testing.T) {
	reader, err := download("key")
	require.NoError(t, err)
	t.Cleanup(func() { _ = reader.Close() })

	_, err = io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
}

// Not flagged: a deferred SkipNow runs after the Close, and one behind go ends another goroutine.
func TestDeferredSkip(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	defer t.SkipNow()
	go t.SkipNow()

	listener.Close()
}

// Not flagged: the Fatal ends the subtest, and this test goes on to the Close.
func TestFatalInSubtest(t *testing.T) {
	reader, err := download("key")
	require.NoError(t, err)

	t.Run("read", func(t *testing.T) {
		if _, err := io.ReadAll(reader); err != nil {
			t.Fatal(err)
		}
	})

	reader.Close()
}

// The final write can fail after every chunk in the loop succeeded.
func TestRequireWriteErrorInMessage(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80") // want `the require\.NoError on line 304 can skip`
	require.NoError(t, err)

	for _, chunk := range []string{"first", "second"} {
		_, err = conn.Write([]byte(chunk))
		if err != nil {
			conn.Close()

			break
		}
	}

	_, other := conn.Write([]byte("end"))
	require.NoError(t, other, "previous write: %v", err)
	conn.Close()
}
