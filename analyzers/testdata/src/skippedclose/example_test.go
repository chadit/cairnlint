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

// wrapped embeds *testing.T to test whether skippedclose recognizes calls to the promoted Fatal method.
type wrapped struct{ *testing.T }

// TestDownload checks the full diagnostic when a read error leads to t.Fatalf before reader.Close.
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

// TestHaltingMethods checks that Fatal, FailNow, Skip, Skipf, and SkipNow can each skip Close.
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

// TestPromotedFatal checks that Fatal can skip Close when the suite embeds *testing.T.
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

// TestClosedBeforeFatal checks that only the verbose branch calls Fatal with the reader still open.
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

// TestRequireAfterRead checks that NoError can skip Close when the read reuses err and fails.
func TestRequireAfterRead(t *testing.T) {
	reader, err := download("key") // want `the require\.NoError on line 146 can skip`
	require.NoError(t, err)

	_, err = io.ReadAll(reader)
	require.NoError(t, err)

	reader.Close()
}

// TestRequireMethod checks that a failed Len assertion can skip reader.Close.
func TestRequireMethod(t *testing.T) {
	reader, err := download("key") // want `the checks\.Len on line 159 can skip`
	require.NoError(t, err)

	checks := require.New(t)

	stored, _ := io.ReadAll(reader)
	checks.Len(string(stored), 4)

	reader.Close()
}

// TestRequireReadsValue checks that Equal can skip Close whether it compares the reader or its size.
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

// TestDotImportedCheck verifies that the analyzer recognizes a dot-imported NoError after a read.
func TestDotImportedCheck(t *testing.T) {
	reader, err := download("key") // want `the NoError on line 185 can skip`
	NoError(t, err)

	_, err = io.ReadAll(reader)
	NoError(t, err)

	reader.Close()
}

// TestRequireOpen checks that NoError and NotNil let a successful download reach reader.Close.
func TestRequireOpen(t *testing.T) {
	reader, err := download("key")
	require.NoError(t, err)
	require.NotNil(t, reader)

	reader.Close()
}

// TestRequireMethodOpen checks that a bound NoError can only stop the test when the download failed.
func TestRequireMethodOpen(t *testing.T) {
	checks := require.New(t)

	reader, err := download("key")
	checks.NoError(err)

	reader.Close()
}

// TestRequireAfterWriteCleanup checks that the loop closes the connection on a write error before NoError can fail.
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

// TestRequireMethodAfterWriteCleanup checks that NoErrorf only fails after the loop has closed the connection.
func TestRequireMethodAfterWriteCleanup(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80")
	require.NoError(t, err)

	for _, chunk := range []string{"first", "second"} {
		_, err = conn.Write([]byte(chunk))
		if err != nil {
			conn.Close()

			break
		}
	}

	require.New(t).NoErrorf(err, "write failed")
	conn.Close()
}

// TestRequireError checks that each early return follows an assertion that the download failed.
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

// TestRequireNew checks that require.New creates the assertion object without running a check.
func TestRequireNew(t *testing.T) {
	reader, err := download("key")
	if err != nil {
		t.Fatal(err)
	}

	checks := require.New(t)

	reader.Close()
	checks.Len("body", 4)
}

// TestCleanup checks that t.Cleanup closes the reader even if NoError stops the test after a read error.
func TestCleanup(t *testing.T) {
	reader, err := download("key")
	require.NoError(t, err)
	t.Cleanup(func() { _ = reader.Close() })

	_, err = io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
}

// TestDeferredSkip checks that neither a deferred SkipNow nor one in another goroutine skips listener.Close.
func TestDeferredSkip(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	defer t.SkipNow()
	go t.SkipNow()

	listener.Close()
}

// TestFatalInSubtest checks that the parent still reaches reader.Close when Fatal ends the subtest.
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

// TestRequireWriteErrorInMessage checks that NoError can skip Close when the loop error appears only in the message.
func TestRequireWriteErrorInMessage(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80") // want `the require\.NoError on line 332 can skip`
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

// TestRequireWriteBeforeFallback checks that a failed write can skip Close even though a successful retry returns early.
func TestRequireWriteBeforeFallback(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80") // want `the require\.NoError on line 350 can skip`
	if err == nil {
		_, err = conn.Write([]byte("payload"))
	} else {
		conn, err = net.Dial("tcp", "127.0.0.1:81")
		if err == nil {
			conn.Close()

			return
		}
	}

	require.NoError(t, err, "connection %v", conn)
	conn.Close()
}

// TestRequireWriteOrFallback checks that a failed write can skip Close when both branches reach NoError.
func TestRequireWriteOrFallback(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80") // want `the require\.NoError on line 363 can skip`
	if err == nil {
		_, err = conn.Write([]byte("payload"))
	} else {
		conn, err = net.Dial("tcp", "127.0.0.1:81")
	}

	require.NoError(t, err)
	conn.Close()
}

// TestRequireWriteAfterFallbackReturn checks that only the fallback connection gets closed early.
func TestRequireWriteAfterFallbackReturn(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80") // want `the require\.NoError on line 378 can skip`
	if err == nil {
		_, err = conn.Write([]byte("payload"))
	} else if conn, err = net.Dial("tcp", "127.0.0.1:81"); err == nil {
		conn.Close()

		return
	}

	require.NoError(t, err)
	conn.Close()
}

// TestRequireWriteOrFallbackFatal checks that a failed write can reach NoError without a second dial.
func TestRequireWriteOrFallbackFatal(t *testing.T) {
	conn, err := net.Dial("tcp", "127.0.0.1:80") // want `the require\.NoError on line 391 can skip`
	if err == nil {
		_, err = conn.Write([]byte("payload"))
	} else if conn, err = net.Dial("tcp", "127.0.0.1:81"); err != nil {
		t.Fatal(err)
	}

	require.NoError(t, err)
	conn.Close()
}
