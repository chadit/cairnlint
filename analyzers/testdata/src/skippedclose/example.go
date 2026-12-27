package skippedclose

import (
	"errors"
	"io"
	"log"
	"net"
	"os"
)

// Flagged: a failed write returns before the Close, with the full default message.
func returnBeforeClose(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `^conn is closed by a plain Close that the return on line 19 can skip, which leaks it; add defer conn\.Close\(\) after the error check$`
	if err != nil {
		return err
	}

	if _, err := conn.Write([]byte("ping")); err != nil {
		return err
	}

	return conn.Close()
}

// Flagged: a file can be open for writing, so the message also offers a Close on that path.
func failedCopy(path string, reader io.Reader) error {
	f, err := os.Create(path) // want `^f is closed by a plain Close that the return on line 33 can skip, which leaks it; add defer f\.Close\(\) after the error check; a file open for writing can keep its checked Close if that path closes it too$`
	if err != nil {
		return err
	}

	if _, err := io.Copy(f, reader); err != nil {
		return err
	}

	return f.Close()
}

// Flagged: a defer per iteration would hold every connection, so the message asks for a function.
func continueBeforeClose(addrs []string) {
	for _, addr := range addrs {
		conn, err := net.Dial("tcp", addr) // want `^conn is closed by a plain Close that the continue on line 48 can skip, which leaks it; move the loop body into a function that defers conn\.Close\(\)$`
		if err != nil {
			continue
		}

		if _, err := conn.Write([]byte("ping")); err != nil {
			continue
		}

		conn.Close()
	}
}

// Flagged: the break ends the loop that opens the connection.
func breakBeforeClose(addrs []string, limit int) {
	for sent, addr := range addrs {
		conn, err := net.Dial("tcp", addr) // want `the break on line 64 can skip`
		if err != nil {
			continue
		}

		if sent == limit {
			break
		}

		conn.Close()
	}
}

// Flagged: the label names the loop outside the one that the continue sits in.
func labeledContinue(addrs []string, blocked []string) {
next:
	for _, addr := range addrs {
		conn, err := net.Dial("tcp", addr) // want `the continue on line 82 can skip`
		if err != nil {
			continue
		}

		for _, other := range blocked {
			if other == addr {
				continue next
			}
		}

		conn.Close()
	}
}

// Flagged: the next pass overwrites the variable, though its declaration is outside the loop.
func continueDropsOuterVariable(addrs []string) error {
	var (
		conn net.Conn
		err  error
	)

	for _, addr := range addrs {
		conn, err = net.Dial("tcp", addr) // want `the continue on line 104 can skip`
		if err != nil {
			return err
		}

		if conn.RemoteAddr().Network() == "unix" {
			continue
		}

		conn.Close()
	}

	return nil
}

// Flagged: a continue in a switch goes on with the loop around it.
func continueInSwitch(addrs []string) {
	for _, addr := range addrs {
		conn, err := net.Dial("tcp", addr) // want `the continue on line 123 can skip`
		if err != nil {
			continue
		}

		switch conn.RemoteAddr().Network() {
		case "unix":
			continue
		}

		conn.Close()
	}
}

// Flagged: a method on a value that is no stream opens the file.
func openInRoot(root *os.Root, path string) ([]byte, error) {
	f, err := root.Open(path) // want `the return on line 139 can skip`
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

// Flagged: the Close has no result.
func closeWithoutResult() error {
	target, err := openHandle() // want `the return on line 155 can skip`
	if err != nil {
		return err
	}

	if target.id == 0 {
		return errEmpty
	}

	target.Close()

	return nil
}

// Flagged: skip returns after a successful open too.
func independentCondition(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 167 can skip`
	if err != nil || skip {
		return err
	}

	return conn.Close()
}

// Flagged: the else of the error check runs on success.
func elseOfErrorCheck(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 179 can skip`
	if err != nil {
		log.Print(err)
	} else if skip {
		return nil
	}

	return conn.Close()
}

// Flagged: the second case runs on success, unlike the one above it.
func otherCase(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 194 can skip`
	switch {
	case err != nil:
		return err
	case skip:
		log.Print(err)

		return nil
	}

	return conn.Close()
}

// Flagged: by the second check, err belongs to the write.
func reusedError(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 209 can skip`
	if err != nil {
		return err
	}

	_, err = conn.Write([]byte("ping"))
	if err != nil {
		return err
	}

	return conn.Close()
}

// Flagged: the else belongs to a check of the write, since err was reused.
func elseOfReusedError(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 226 can skip`
	if err != nil {
		return err
	}

	_, err = conn.Write([]byte("ping"))
	if err == nil {
		log.Print("sent")
	} else {
		return err
	}

	return conn.Close()
}

// Flagged: a success check that goes on to the next statement stops nothing.
func successCheckGoesOn(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 240 can skip`
	if err == nil {
		log.Print("connected")
	}

	if skip {
		return nil
	}

	return conn.Close()
}

// Flagged: the check above the open is about the call before it.
func successCheckAboveOpen(addr string, skip bool) error {
	err := os.Remove(addr)
	if err == nil {
		return nil
	}

	conn, err := net.Dial("tcp", addr) // want `the return on line 259 can skip`
	if err != nil {
		return err
	}

	if skip {
		return nil
	}

	return conn.Close()
}

// Flagged: only the first path closes the connection.
func closedBeforeOtherReturn(addr string, skip, stop bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 279 can skip`
	if err != nil {
		return err
	}

	if skip {
		conn.Close()

		return nil
	}

	if stop {
		return nil
	}

	return conn.Close()
}

// Flagged: nothing after the panic, the log.Fatal, or the os.Exit sees the closed connection.
func closedBeforeProcessEnds(addrs []string, code int) error {
	first, err := net.Dial("tcp", addrs[0]) // want `the return on line 298 can skip`
	if err != nil {
		return err
	}

	if code == 1 {
		first.Close()
		panic("first")
	}

	if code == 2 {
		return nil
	}

	first.Close()

	second, err := net.Dial("tcp", addrs[1]) // want `the return on line 314 can skip`
	if err != nil {
		return err
	}

	if code == 3 {
		second.Close()
		log.Fatalf("second: %d", code)
	}

	if code == 4 {
		return nil
	}

	second.Close()

	third, err := net.Dial("tcp", addrs[2]) // want `the return on line 330 can skip`
	if err != nil {
		return err
	}

	if code == 5 {
		third.Close()
		os.Exit(code)
	}

	if code == 6 {
		return nil
	}

	return third.Close()
}

// Flagged: the break leaves the loop that holds the return, so the return never follows that Close.
func closedBeforeBreak(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 351 can skip`
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		if chunk == "" {
			conn.Close()

			break
		}

		if _, err := conn.Write([]byte(chunk)); err != nil {
			return err
		}
	}

	return conn.Close()
}

// Flagged: the Close and the return sit in opposite arms of an if.
func closedInOtherArm(addr string, keep bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 368 can skip`
	if err != nil {
		return err
	}

	if keep {
		conn.Close()
	} else {
		return nil
	}

	return conn.Close()
}

// Flagged: the Close and the return sit in two cases of a switch.
func closedInOtherCase(addr string, mode int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 385 can skip`
	if err != nil {
		return err
	}

	switch mode {
	case 1:
		conn.Close()
	case 2:
		return nil
	}

	return conn.Close()
}

// Flagged: the Close and the return sit in two cases of a select.
func closedInOtherComm(addr string, stop, done <-chan struct{}) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 402 can skip`
	if err != nil {
		return err
	}

	select {
	case <-stop:
		conn.Close()
	case <-done:
		return nil
	}

	return conn.Close()
}

// Flagged: the init of an if opens the connection, and the body can run on success.
func openInCheckInit(addr string, skip bool) error {
	var (
		conn net.Conn
		err  error
	)

	if conn, err = net.Dial("tcp", addr); err != nil || skip { // want `the return on line 416 can skip`
		return err
	}

	return conn.Close()
}

// Flagged: the connection is open for the whole body, and the return skips the Close there.
func openInSuccessInit(addr string, skip bool) {
	if conn, err := net.Dial("tcp", addr); err == nil { // want `the return on line 426 can skip`
		if skip {
			return
		}

		conn.Close()
	}
}

// Flagged: the returned call takes the address, not the connection.
func returnedCallTakesAddress(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 441 can skip`
	if err != nil {
		return err
	}

	if skip {
		return errors.New(conn.LocalAddr().String())
	}

	return conn.Close()
}

// Flagged: a method called through a type assertion only borrows the connection.
func assertedForMethod(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 455 can skip`
	if err != nil {
		return err
	}

	if err := conn.(*net.TCPConn).SetNoDelay(true); err != nil {
		return err
	}

	return conn.Close()
}

// Flagged: no case tests the error, so the default runs on success.
func defaultWithoutErrorCase(addr string, mode int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 472 can skip`
	if err != nil {
		return err
	}

	switch {
	case mode == 1:
		log.Print("first")
	default:
		return nil
	}

	return conn.Close()
}

// Flagged: the case above takes every failed open, so the default runs on success.
func defaultBelowFailureCase(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 485 can skip`
	switch {
	case err != nil:
		log.Print(err)
	default:
		return nil
	}

	return conn.Close()
}

// Flagged: the first case runs before the one that tests for success.
func caseAboveSuccessCase(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 496 can skip`
	switch {
	case skip:
		return nil
	case err == nil:
		log.Print("connected")
	}

	return conn.Close()
}

// Flagged: the wrapped error is the one from the write.
func wrappedReusedError(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 514 can skip`
	if err != nil {
		return err
	}

	_, err = conn.Write([]byte("ping"))
	err = &net.OpError{Op: "write", Err: err}
	if err != nil {
		return err
	}

	return conn.Close()
}

// Flagged: the open error moves to dialErr, and err gets the one from the removal.
func movedOpenError(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 528 can skip`

	var dialErr error

	dialErr, err = err, os.Remove(addr)
	if err != nil {
		return errors.Join(dialErr, err)
	}

	return conn.Close()
}

// Flagged: the joined error can be the one from the Sync, which needs an open file.
func joinedWithLaterError(path string) error {
	f, err := os.Create(path) // want `the return on line 543 can skip`
	if err != nil {
		return err
	}

	err = errors.Join(err, f.Sync())
	if err != nil {
		return err
	}

	return f.Close()
}

// An empty slice skips the loop and its Close.
func closedInLoop(addr string, chunks []string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 565 can skip`
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		if chunk == "" {
			conn.Close()

			break
		}
	}

	if len(chunks) == 0 {
		return errEmpty
	}

	return conn.Close()
}

// The new error is non-nil even when the dial succeeds.
func wrappedOpenError(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 576 can skip`
	err = &net.OpError{Op: "dial", Err: err}
	if err != nil {
		return err
	}

	return conn.Close()
}

// A successful dial reaches the default through fallthrough.
func fallthroughOnSuccess(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 592 can skip`
	switch {
	case err != nil:
		return err
	case err == nil:
		fallthrough
	default:
		if skip {
			return errEmpty
		}
	}

	return conn.Close()
}

// Both fallthroughs bypass the tests, including the final error check.
func chainedFallthrough(addr string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 608 can skip`
	switch {
	case err == nil:
		fallthrough
	case skip:
		fallthrough
	case err != nil:
		return err
	}

	return conn.Close()
}

// The loop can skip its only Close when limit is zero.
func closedInForLoop(addr string, limit int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 628 can skip`
	if err != nil {
		return err
	}

	for limit > 0 {
		conn.Close()

		break
	}

	if limit == 0 {
		return errEmpty
	}

	return conn.Close()
}

// The first dial failed, but the write needs an open connection from the retry.
func writeAfterRetry(addr, fallback string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 645 can skip`
	if err != nil {
		conn, err = net.Dial("tcp", fallback)
		if err == nil {
			_, err = conn.Write([]byte("ping"))
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// Direct entry to case 2 skips the Close in case 1.
func directEntryAfterFallthrough(addr string, mode int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 664 can skip`
	if err != nil {
		return err
	}

	switch mode {
	case 1:
		conn.Close()

		fallthrough
	case 2:
		return nil
	}

	return conn.Close()
}

// A write can fail on a chunk for which cleanup is disabled.
func conditionalCloseOnWriteError(addr string, chunks []string, cleanup bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 687 can skip`
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		_, err = conn.Write([]byte(chunk))
		if err != nil && cleanup {
			conn.Close()

			break
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// The flag can force an error even when the dial succeeds.
func wrappedOnEitherCondition(addr string, annotate bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 701 can skip`
	if err != nil || annotate {
		err = &net.OpError{Op: "dial", Err: err}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// Matching nil creates a new error on success and skips the Close.
func wrappedOnSuccess(addr string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 715 can skip`
	if errors.Is(err, nil) {
		err = &net.OpError{Op: "dial", Err: err}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// A successful retry leaves the connection open if the write fails.
func writeInsideRetry(addr, fallback string) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 732 can skip`
	if err != nil {
		conn, err = net.Dial("tcp", fallback)
		if err != nil {
			return err
		}

		_, err = conn.Write([]byte("ping"))
		if err != nil {
			return err
		}
	}

	return conn.Close()
}

// Only failed writes close the connection inside the loop.
func returnAfterSuccessfulWrite(addr string, chunks []string, stop bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 756 can skip`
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

	if err == nil && stop {
		return nil
	}

	return conn.Close()
}

// The first break can leave the loop with the connection open.
func breakBeforeWriteCleanup(addr string, chunks []string, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 782 can skip`
	if err != nil {
		return err
	}

	for _, chunk := range chunks {
		if _, err = conn.Write([]byte(chunk)); err != nil {
			if skip {
				break
			}

			conn.Close()

			break
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// The last failed write leaves conn open because the break skips both Close and the retry.
func breakBeforeWriteRetry(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 813 can skip`
	if err != nil {
		return err
	}

	for attempt := range maxAttempts {
		if _, err = conn.Write(payload); err == nil {
			return conn.Close()
		} else {
			if attempt == maxAttempts-1 {
				break
			}

			conn.Close()

			conn, err = net.Dial("tcp", addr)
			if err != nil {
				return err
			}
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// The last attempt can skip cleanup even when the retry shares the loop body with the write.
func breakBeforeRetryWithoutElse(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 845 can skip`
	if err != nil {
		return err
	}

	for attempt := range maxAttempts {
		_, err = conn.Write(payload)
		if err == nil {
			return conn.Close()
		}

		if attempt == maxAttempts-1 {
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

// breakAfterPayloadWrite can leave the payload error in err even though the header went out.
func breakAfterPayloadWrite(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 875 can skip`
	if err != nil {
		return err
	}

	for range maxAttempts {
		_, err = conn.Write([]byte("header"))
		if err == nil {
			_, err = conn.Write(payload)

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

// breakOnPayloadFailure skips the retry because only a failed header takes the else branch.
func breakOnPayloadFailure(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 906 can skip`
	if err != nil {
		return err
	}

	for range maxAttempts {
		if _, err = conn.Write([]byte("header")); err == nil {
			if _, err = conn.Write(payload); err != nil {
				break
			}

			return conn.Close()
		} else {
			conn.Close()

			conn, err = net.Dial("tcp", addr)
			if err != nil {
				return err
			}
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// breakAfterSuccessfulDial can leave the last write error in err because the outer check tests the dial.
func breakAfterSuccessfulDial(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 936 can skip`
	if err == nil {
		for attempt := range maxAttempts {
			_, err = conn.Write(payload)
			if err == nil {
				return conn.Close()
			}

			if attempt == maxAttempts-1 && os.IsTimeout(err) {
				break
			}

			conn.Close()

			conn, err = net.Dial("tcp", addr)
			if err != nil {
				return err
			}
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// A successful dial can reach the default with cleanup disabled.
func conditionalCloseBeforeFallthrough(addr string, keep, done bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 957 can skip`
	switch {
	case err != nil:
		return err
	case keep:
		break
	case err == nil:
		if done {
			conn.Close()
		}

		fallthrough
	default:
		return nil
	}

	return conn.Close()
}

// A successful dial can enter below the case that closes the connection.
func closedAboveSuccessCase(addr string, keep, skip bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 978 can skip`
	switch {
	case err != nil:
		return err
	case keep:
		break
	case skip:
		conn.Close()

		fallthrough
	case err == nil:
		fallthrough
	default:
		return nil
	}

	return conn.Close()
}

// The first success check cannot rule out a successful retry.
func retryAfterSuccessReturn(addr, fallback string, stop bool) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 994 can skip`
	if fallback != "" {
		if err == nil {
			return conn.Close()
		}

		conn, err = net.Dial("tcp", fallback)
		if stop {
			return err
		}
	}

	if err != nil {
		return err
	}

	return conn.Close()
}

// An earlier lookup can fail even when Create succeeds.
func unrelatedLookupError(path string, lookupErr error) error {
	f, err := os.Create(path) // want `the return on line 1013 can skip`
	if os.IsNotExist(lookupErr) {
		err = lookupErr
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// breakAfterPayloadCallback reaches the break with a write error because
// returning from the callback leaves the loop running.
func breakAfterPayloadCallback(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 1052 can skip`
	if err != nil {
		return err
	}

	for range maxAttempts {
		_, err = conn.Write([]byte("header"))
		if err == nil {
			run(func() error {
				if _, err = conn.Write(payload); err != nil {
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

// returnFromRetryCallback skips the break on a failed payload write, but
// the caller still sees the error and returns with the connection open.
func returnFromRetryCallback(addr string, payload []byte, maxAttempts int) error {
	conn, err := net.Dial("tcp", addr) // want `the return on line 1090 can skip`
	if err != nil {
		return err
	}

	run(func() error {
		for range maxAttempts {
			_, err = conn.Write([]byte("header"))
			if err == nil {
				_, err = conn.Write(payload)
				if err != nil {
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
