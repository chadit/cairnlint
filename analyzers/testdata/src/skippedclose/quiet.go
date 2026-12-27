package skippedclose

import (
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/smtp"
	"os"
)

// errEmpty represents a failure after a successful resource open.
var errEmpty = errors.New("empty")

// handle holds a resource whose Close can't fail.
type handle struct{ id int }

// Close releases the resource.
func (*handle) Close() {}

// openHandle returns a handle that its caller has to close.
func openHandle() (*handle, error) { return &handle{}, nil }

// takeHandle reports with a bool whether a handle was free.
func takeHandle() (*handle, bool) { return &handle{}, true }

// hooks has a field named Close, which is no method.
type hooks struct{ Close func() }

// openHooks returns the hooks of a plugin.
func openHooks() (*hooks, error) { return &hooks{Close: func() {}}, nil }

// session needs a context to close.
type session struct{ id int }

// Close ends the session.
func (*session) Close(ctx context.Context) error { return ctx.Err() }

// openSession returns a session that its caller has to close.
func openSession() (*session, error) { return &session{}, nil }

// owner keeps a connection that it was given.
type owner struct{ conn net.Conn }

// run stands in for a callee that may skip its function literal, which a caller cannot rule out.
func run(work func() error) { _ = work() }

// adopt takes over conn and closes it.
func adopt(conn net.Conn) error { return conn.Close() }

// Not flagged: the Close is deferred.
func deferredClose(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("ping")); err != nil {
		return err
	}

	return conn.Close()
}

// Not flagged: a field may own the Close.
func assignedToField(addr string, keeper *owner) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	keeper.conn = conn

	if _, err := conn.Write([]byte("ping")); err != nil {
		return err
	}

	return conn.Close()
}

// Not flagged: a type assertion gives the connection to another variable, which the defer closes.
func assertedToVariable(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	tcp := conn.(*net.TCPConn)
	defer tcp.Close()

	if err := tcp.SetNoDelay(true); err != nil {
		return err
	}

	return conn.Close()
}

// Not flagged: a type switch gives the connection to another variable too.
func switchedOnType(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	switch typed := conn.(type) {
	case *net.TCPConn:
		return typed.Close()
	}

	return conn.Close()
}

// Not flagged: the deferred closure closes whatever connection the literal leaves in the variable.
func openedInLiteral(addr string, skip bool) error {
	var conn net.Conn

	dial := func() error {
		var err error

		conn, err = net.Dial("tcp", addr)
		if err != nil {
			return err
		}

		if skip {
			return errEmpty
		}

		return conn.Close()
	}

	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()

	return dial()
}

// Not flagged: the break keeps the first TCP connection, and the defer below the loop closes it.
func breakKeepsOuterVariable(addrs []string) error {
	var (
		conn net.Conn
		err  error
	)

	for _, addr := range addrs {
		conn, err = net.Dial("tcp", addr)
		if err != nil {
			return err
		}

		if conn.RemoteAddr().Network() == "tcp" {
			break
		}

		conn.Close()
	}

	defer conn.Close()

	return nil
}

// Not flagged: the failed write closes the connection before it returns.
func closedOnThatPath(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if _, err := conn.Write([]byte("ping")); err != nil {
		conn.Close()

		return err
	}

	return conn.Close()
}

// Not flagged: the init of the if closes the connection before the return in its body.
func closedInInit(addr string, stop bool) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if stop {
		if err := conn.Close(); err != nil {
			return err
		}

		return nil
	}

	return conn.Close()
}

// Not flagged: the condition of the if closes the connection.
func closedInCondition(addr string, stop bool) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if stop && conn.Close() == nil {
		return nil
	}

	return conn.Close()
}

// Not flagged: the return closes the connection itself.
func closedInReturn(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if _, err := conn.Write([]byte("ping")); err != nil {
		return errors.Join(err, conn.Close())
	}

	return conn.Close()
}

// Not flagged: the nil check closes every connection there is to close.
func closedUnlessNil(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if _, err := conn.Write([]byte("ping")); err != nil {
		if conn != nil {
			conn.Close()
		}

		return err
	}

	return conn.Close()
}

// Not flagged: the Close and the return sit in the same case.
func closedInSameCase(addr string, mode int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	switch mode {
	case 1:
		conn.Close()

		return nil
	}

	return conn.Close()
}

// The return inside the loop only runs after the connection closes.
func closeBeforeLoopReturn(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		if chunk == "" {
			conn.Close()

			return errEmpty
		}
	}

	return conn.Close()
}

// Not flagged: the return ends the literal, so this function goes on with the connection closed.
func closedInLiteral(addr string, stop bool) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	run(func() error { return conn.Close() })

	if stop {
		return nil
	}

	return conn.Close()
}

// Not flagged: every return here means that nothing was opened, and reading err leaves it as it was.
func openErrorChecks(addr string) error {
	conn, err := net.Dial("tcp", addr)
	dialErr := err

	if errors.Is(err, net.ErrClosed) {
		return dialErr
	}

	if conn == nil {
		return err
	}

	if (err != nil) || conn == nil {
		return err
	}

	return conn.Close()
}

// Not flagged: the caller wants the open to fail.
func openMustFail(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err == nil {
		return errEmpty
	}

	return conn.Close()
}

// Not flagged: the else of err == nil only runs on failure.
func elseOfSuccessCheck(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err == nil {
		log.Print("connected")
	} else {
		return err
	}

	return conn.Close()
}

// Not flagged: a successful open already returned, so the second return only runs on failure.
func returnBelowSuccessCheck(addr string, optional bool) error {
	conn, err := net.Dial("tcp", addr)
	if optional {
		if err == nil {
			return conn.Close()
		}

		return errEmpty
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// Not flagged: the case tests the error.
func caseOnError(addr string) error {
	conn, err := net.Dial("tcp", addr)
	switch {
	case err != nil:
		return err
	}

	return conn.Close()
}

// Not flagged: the whole switch is on the error.
func switchOnError(addr string) error {
	conn, err := net.Dial("tcp", addr)
	switch err {
	case nil:
	default:
		return err
	}

	return conn.Close()
}

// Not flagged: the loop only runs while the open fails.
func retriedInLoop(addr string, tries int) error {
	conn, err := net.Dial("tcp", addr)
	for err != nil {
		if tries--; tries == 0 {
			return err
		}

		conn, err = net.Dial("tcp", addr)
	}

	return conn.Close()
}

// Not flagged: the retry sets both variables, so err is about the connection again.
func retriedOnce(addr, fallback string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		err = os.WriteFile(addr, nil, 0o600)
		log.Print(err)

		conn, err = net.Dial("tcp", fallback)
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// A successful fallback returns before the outer error handler resumes.
func optionalRetry(addr, fallback string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		if fallback != "" {
			conn, err = net.Dial("tcp", fallback)
			if err == nil {
				return conn.Close()
			}
		}

		return err
	}

	return conn.Close()
}

// Both dials must fail to reach the return after the initializer.
func retryInInitializer(addr, fallback string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		if conn, err = net.Dial("tcp", fallback); err == nil {
			return conn.Close()
		}

		return err
	}

	return conn.Close()
}

// Not flagged: adopt may close the connection.
func passedToReturnedCall(addr string, keep bool) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if keep {
		return adopt(conn)
	}

	return conn.Close()
}

// The analyzer excludes paths that end in log.Fatal, os.Exit, or panic.
func processEnds(addr string, code int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	switch code {
	case 1:
		log.Fatal("first")
	case 2:
		os.Exit(code)
	case 3:
		panic("third")
	}

	return conn.Close()
}

// Not flagged: the goto lands on the Close.
func gotoClose(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if _, err = conn.Write([]byte("ping")); err != nil {
		goto done
	}

	log.Print("sent")

done:
	conn.Close()

	return err
}

// Not flagged: each jump lands on a statement above the Close.
func jumpsInsideList(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		if chunk == "" {
			continue
		}

		if chunk == "end" {
			break
		}
	}

outer:
	for _, chunk := range chunks {
		for range chunk {
			continue outer
		}
	}

	return conn.Close()
}

// Not flagged: each break ends the switch or the select it sits in, not the loop.
func breakInSwitch(addrs []string, done <-chan struct{}) {
	for _, addr := range addrs {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			continue
		}

		switch addr {
		case "":
			break
		}

		select {
		case <-done:
			break
		default:
		}

		conn.Close()
	}
}

// Not flagged: a fallthrough goes on with the next case.
func fallthroughInLoop(addrs []string) {
	for _, addr := range addrs {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			continue
		}

		switch addr {
		case "":
			log.Print("empty")

			fallthrough
		default:
			log.Print("dialed")
		}

		conn.Close()
	}
}

// Not flagged: review keeps a goto, even one that skips the Close.
func gotoRetry(addrs []string, tries int) {
again:
	for _, addr := range addrs {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			continue
		}

		if tries--; tries > 0 {
			goto again
		}

		conn.Close()
	}
}

// Not flagged: the return ends the literal, not this function.
func returnInLiteral(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	run(func() error { return errEmpty })

	return conn.Close()
}

// Not flagged: opennodefer reports a file opened with os.Open.
func openedForReading(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	content, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}

	f.Close()

	return content, nil
}

// Not flagged: stmtnoclose reports a prepared statement.
func preparedStatement(db *sql.DB, query string) error {
	stmt, err := db.Prepare(query)
	if err != nil {
		return err
	}

	if _, err := stmt.Exec(); err != nil {
		return err
	}

	return stmt.Close()
}

// Not flagged: sqlclosecheck reports rows.
func queriedRows(db *sql.DB, query string) error {
	rows, err := db.Query(query)
	if err != nil {
		return err
	}

	if err := rows.Err(); err != nil {
		return err
	}

	return rows.Close()
}

// Not flagged: the decompressor wraps a reader that its caller holds.
func wrappedReader(reader io.Reader) ([]byte, error) {
	unzipped, err := gzip.NewReader(reader)
	if err != nil {
		return nil, err
	}

	content, err := io.ReadAll(unzipped)
	if err != nil {
		return nil, err
	}

	return content, unzipped.Close()
}

// Not flagged: the compressor wraps a writer that its caller holds.
func wrappedWriter(writer io.Writer, content []byte) error {
	zipped, err := flate.NewWriter(writer, flate.BestSpeed)
	if err != nil {
		return err
	}

	if _, err := zipped.Write(content); err != nil {
		return err
	}

	return zipped.Close()
}

// Not flagged: the archive holds the file behind an entry.
func openedZipEntry(entry *zip.File) ([]byte, error) {
	content, err := entry.Open()
	if err != nil {
		return nil, err
	}

	raw, err := io.ReadAll(content)
	if err != nil {
		return nil, err
	}

	return raw, content.Close()
}

// Not flagged: the client owns the connection that the message goes over.
func mailBody(client *smtp.Client, text []byte) error {
	body, err := client.Data()
	if err != nil {
		return err
	}

	if _, err := body.Write(text); err != nil {
		return err
	}

	return body.Close()
}

// Not flagged: no check of a discarded error shows whether the connection is open.
func blankError(addr string, skip bool) {
	conn, _ := net.Dial("tcp", addr)
	if skip {
		return
	}

	conn.Close()
}

// Not flagged: the error goes to a slice element, so its check can't be followed.
func errorIntoElement(addr string, errs []error) {
	var conn net.Conn

	conn, errs[0] = net.Dial("tcp", addr)
	if errs[0] != nil {
		return
	}

	conn.Close()
}

// Not flagged: the check starts from calls that return an error, and this one returns a bool.
func boolResult() error {
	target, ok := takeHandle()
	if !ok {
		return nil
	}

	if target.id == 0 {
		return errEmpty
	}

	target.Close()

	return nil
}

// Not flagged: Close is a field.
func closeField(skip bool) error {
	plugin, err := openHooks()
	if err != nil {
		return err
	}

	if skip {
		return nil
	}

	plugin.Close()

	return nil
}

// Not flagged: a Close with a parameter is another method.
func closeWithContext(ctx context.Context, skip bool) error {
	current, err := openSession()
	if err != nil {
		return err
	}

	if skip {
		return nil
	}

	return current.Close(ctx)
}

// Not flagged: a successful open takes the first case, so the default only runs on failure.
func defaultBelowSuccessCase(addr string) error {
	conn, err := net.Dial("tcp", addr)
	switch {
	case err == nil:
		log.Print("connected")
	default:
		return err
	}

	return conn.Close()
}

// A failed dial can include the connection in the error message.
func wrappedWithConn(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		err = fmt.Errorf("dial %v: %w", conn, err)
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// Not flagged: only a failed open is wrapped, and the second check still tests it.
func wrappedInCheck(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		err = &net.OpError{Op: "dial", Err: err}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// Not flagged: the process ends above each return.
func returnBelowProcessEnd(addr string, code int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	if code == 1 {
		log.Fatal("first")

		return errEmpty
	}

	if code == 2 {
		os.Exit(code)

		return errEmpty
	}

	return conn.Close()
}

// Not flagged: a successful open takes the middle case, so the default above it and the case below it only run on failure.
func casesAroundSuccessCase(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr)
	switch {
	default:
		return err
	case err == nil:
		log.Print("connected")
	case skip:
		return errEmpty
	}

	return conn.Close()
}

// The only successful dial that reaches the default already ran Close.
func closedBeforeFallthrough(addr string, keep bool) error {
	conn, err := net.Dial("tcp", addr)
	switch {
	case err != nil:
		return err
	case keep:
		break
	case err == nil:
		conn.Close()

		fallthrough
	default:
		return nil
	}

	return conn.Close()
}

// Only a failed dial reaches the else branch.
func wrappedInElse(addr string) error {
	conn, err := net.Dial("tcp", addr)
	if err == nil {
		log.Print("connected")
	} else {
		err = fmt.Errorf("dial: %w", err)
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// A successful create cannot match the permission error.
func wrappedPermissionError(path string) error {
	f, err := os.Create(path)
	if errors.Is(err, os.ErrPermission) {
		err = fmt.Errorf("%s needs write access: %w", path, err)
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// Neither sentinel matches a successful create.
func wrappedCreateErrors(path string) error {
	f, err := os.Create(path)
	if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist) {
		err = fmt.Errorf("create %s: %w", path, err)
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// Both operand orders require a dial failure before wrapping.
func wrappedWithFlag(addr string, annotate, verbose bool) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil && annotate {
		err = &net.OpError{Op: "dial", Err: err}
	}

	if verbose && nil != err {
		err = fmt.Errorf("dial %s: %w", addr, err)
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// An empty loop leaves err nil and every write failure closes the connection.
func closedOnWriteFailure(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		_, err = conn.Write([]byte(chunk))
		if err != nil {
			conn.Close()

			break
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// The else branch only runs after a failed write closed the connection.
func writeFailureInElse(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		_, err = conn.Write([]byte(chunk))
		if err != nil {
			conn.Close()

			break
		}
	}

	if err == nil {
		log.Print("sent")
	} else {
		return err
	}

	return conn.Close()
}

// The initializer sets the error that triggers cleanup.
func closedInWriteGuard(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		if _, err = conn.Write([]byte(chunk)); err != nil {
			conn.Close()

			break
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// Logging cannot skip the Close on a failed write.
func loggedBeforeClose(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		_, err = conn.Write([]byte(chunk))
		if err != nil {
			log.Print(err)
			conn.Close()

			break
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// A successful dial reaches the default only through the middle case.
func closedBetweenFallthroughs(addr string, keep, skip bool) error {
	conn, err := net.Dial("tcp", addr)
	switch {
	case err != nil:
		return err
	case keep:
		break
	case err == nil:
		fallthrough
	case skip:
		conn.Close()

		fallthrough
	default:
		return err
	}

	return conn.Close()
}

const parentDirMode = 0o750

// createdAfterMkdir reaches the final error check with the result of whichever Create ran last.
func createdAfterMkdir(dir, path string) error {
	f, err := os.Create(path)
	if f == nil {
		if err = os.MkdirAll(dir, parentDirMode); err != nil {
			return err
		}

		f, err = os.Create(path)
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// createdAfterSuccessfulMkdir can return a directory error only when the first Create failed.
func createdAfterSuccessfulMkdir(dir, path string) error {
	f, err := os.Create(path)
	if os.IsNotExist(err) {
		if err = os.MkdirAll(dir, parentDirMode); err == nil {
			f, err = os.Create(path)
		}
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// closedOnRetrySuccess reaches the final error check after a retry only when that retry failed.
func closedOnRetrySuccess(dir, path string) error {
	f, err := os.Create(path)
	if f == nil {
		if err = os.MkdirAll(dir, parentDirMode); err != nil {
			return err
		}

		f, err = os.Create(path)
		if err == nil {
			return f.Close()
		}
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// createWithFallback checks the fallback error inside the branch, so the retry always precedes that check.
func createWithFallback(dir, path, fallback string) error {
	f, err := os.Create(path)
	if f == nil {
		err = os.MkdirAll(dir, parentDirMode)
		if err != nil {
			return err
		}
	}

	if f == nil {
		f, err = os.Create(fallback)
		if err != nil {
			return err
		}
	}

	return f.Close()
}

// wrappedFileErrors leaves err nil on success because none of the os checks match nil.
func wrappedFileErrors(path string) error {
	f, err := os.Create(path)
	if os.IsExist(err) || os.IsPermission(err) || os.IsTimeout(err) {
		err = fmt.Errorf("creating %s: %w", path, err)
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// retryInElseIf reaches the final error return only when both Create calls failed.
func retryInElseIf(dir, name string) error {
	f, err := os.Create(name)
	if f == nil {
		if err = os.MkdirAll(dir, parentDirMode); err != nil {
			return err
		} else if f, err = os.Create(name); err == nil {
			return f.Close()
		}
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// retryInElse always replaces the MkdirAll result before the final check.
func retryInElse(dir, name string) error {
	f, err := os.Create(name)
	if f == nil {
		if err = os.MkdirAll(dir, parentDirMode); err != nil {
			return err
		} else {
			f, err = os.Create(name)
		}
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// A break after a successful write leaves err nil, so the final Close still runs.
func breakOnWriteSuccess(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for range maxAttempts {
		_, err = conn.Write(payload)
		if err == nil {
			break
		}

		conn.Close()

		conn, err = net.Dial("tcp", addr)
		if err != nil {
			return err
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// breakOnReadyReply reaches the final Close because either reply requires a successful read.
func breakOnReadyReply(addr string, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	const replySize = 1

	var reply [replySize]byte

	for range maxAttempts {
		_, err = conn.Read(reply[:])
		if err == nil && reply[0] == 'Y' {
			break
		}

		if reply[0] == 'N' && err == nil {
			break
		}

		conn.Close()

		conn, err = net.Dial("tcp", addr)
		if err != nil {
			return err
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// breakAfterCheckedPayload reaches the break only on success because a failed
// payload write closes the connection and returns.
func breakAfterCheckedPayload(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for range maxAttempts {
		_, err = conn.Write([]byte("header"))
		if err == nil {
			_, err = conn.Write(payload)
			if err != nil {
				conn.Close()

				return err
			}

			break
		}

		conn.Close()

		conn, err = net.Dial("tcp", addr)
		if err != nil {
			return err
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// breakInsideRetryCallback reaches the break only on success because the
// callback closes the connection and returns on a failed payload write.
func breakInsideRetryCallback(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	run(func() error {
		for range maxAttempts {
			_, err = conn.Write([]byte("header"))
			if err == nil {
				_, err = conn.Write(payload)
				if err != nil {
					conn.Close()

					return err
				}

				break
			}

			conn.Close()

			conn, err = net.Dial("tcp", addr)
			if err != nil {
				return err
			}
		}

		return nil
	})

	if err != nil {
		return err
	}

	return conn.Close()
}

// payloadCallbackClosesOnError reaches the break even on failure, but the
// callback has already closed the connection in that case.
func payloadCallbackClosesOnError(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for range maxAttempts {
		_, err = conn.Write([]byte("header"))
		if err == nil {
			run(func() error {
				if _, err = conn.Write(payload); err != nil {
					conn.Close()

					return err
				}

				log.Print("sent")

				return nil
			})

			break
		}

		conn.Close()

		conn, err = net.Dial("tcp", addr)
		if err != nil {
			return err
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// breakBeforeWrite keeps err nil because each failed dial returns before the next attempt.
func breakBeforeWrite(addr string, stop bool, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return err
	}

	for range maxAttempts {
		if stop {
			break
		}

		_, err = conn.Write([]byte("ping"))
		if err == nil {
			return conn.Close()
		}

		conn.Close()

		conn, err = net.Dial("tcp", addr)
		if err != nil {
			return err
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}
