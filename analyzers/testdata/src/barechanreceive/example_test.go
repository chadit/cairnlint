package barechanreceive

import (
	"testing"
	"testing/synctest"
)

type fakeServer struct {
	onHeld func()
}

func newFakeServer(onHeld func()) *fakeServer {
	return &fakeServer{onHeld: onHeld}
}

func fetch(srv *fakeServer) error {
	srv.onHeld()

	return nil
}

func handshake() error { return nil }

func serve() error { return nil }

func ping() {}

func replaceChan(ch *chan error) { *ch = make(chan error) }

// Flagged: fetch can fail before the server closes held, so the test hangs
// with the error unread in done.
func TestReportedHandlerFiresHeld(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the early return skips close(ready).
func TestReportedCloseAfterEarlyReturn(t *testing.T) {
	ready := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		if err := handshake(); err != nil {
			done <- err
			return
		}
		close(ready)
		done <- serve()
	}()
	<-ready // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: one select waits on both channels.
func TestPassesSelect(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-held:
	case err := <-done:
		t.Fatalf("fetch ended before reaching the held range: %v", err)
	}
}

// Not flagged: the goroutine closes started before anything can return.
func TestPassesStartedClosedFirst(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		close(started)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: *p denotes started, so the goroutine's close through p fires
// started before anything can return.
func TestPassesStartedClosedThroughPointer(t *testing.T) {
	started := make(chan struct{})
	p := &started
	done := make(chan error, resultSlots)
	go func() {
		close(*p)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: *p denotes held, so the test closes held through p before it
// waits on it.
func TestPassesBodyClosesThroughPointer(t *testing.T) {
	held := make(chan struct{})
	p := &held
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close(*p)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a second goroutine always closes stop.
func TestPassesOtherGoroutineFires(t *testing.T) {
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	go func() {
		for range 3 {
			ping()
		}
		close(stop)
	}()
	<-stop
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the body fills the buffered channel one line earlier.
func TestPassesBodyFillsBufferedChannel(t *testing.T) {
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	tmp := make(chan bool, resultSlots)
	tmp <- true
	<-tmp
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a deadlocked bubble fails the test instead of hanging.
func TestPassesSynctestBubble(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		held := make(chan struct{})
		srv := newFakeServer(func() { close(held) })
		done := make(chan error, resultSlots)
		go func() {
			done <- fetch(srv)
		}()
		<-held
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

// Not flagged: parentheses around the callback still pass it to
// synctest.Test, so a deadlocked bubble fails the test instead of hanging.
func TestPassesParenthesizedSynctestBubble(t *testing.T) {
	synctest.Test(t, (func(t *testing.T) {
		held := make(chan struct{})
		srv := newFakeServer(func() { close(held) })
		done := make(chan error, resultSlots)
		go func() {
			done <- fetch(srv)
		}()
		<-held
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}))
}

// Not flagged: the result is read before the test waits on held.
func TestPassesResultReceivedFirst(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Flagged: the goroutine that closes held starts only after the receive, so
// it never runs while the test waits.
func TestReportedFiringGoroutineStartsLater(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	<-held // want `receive`
	go func() {
		close(held)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: a send evaluates its value first, so the send on held waits on its
// own receive.
func TestReportedSendWaitsOnItsOwnValue(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	held <- <-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a parenthesized receive is still a select case.
func TestPassesParenthesizedSelectCase(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case (<-held):
	case err := <-done:
		t.Fatalf("fetch ended before reaching the held range: %v", err)
	}
}

// Not flagged: the range over done reads the result before the test waits on
// held.
func TestPassesResultRangedFirst(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for err := range done {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	<-held
}

// Not flagged: the bare receive is the wait for the result itself.
func TestPassesBareReceiveFromResult(t *testing.T) {
	done := make(chan error, resultSlots)
	go func() {
		if err := handshake(); err != nil {
			return
		}
		done <- serve()
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a second goroutine sends on held from inside its loop, with no
// return ahead of the send.
func TestPassesOtherGoroutineSendsInLoop(t *testing.T) {
	held := make(chan int)
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	go func() {
		for step := range 3 {
			held <- step
		}
	}()
	for range 3 {
		<-held
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the goroutine sends its result on its parameter, which is done, so
// the result sits unread while the test waits on held.
func TestReportedResultSentThroughParameter(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: *p denotes done at the go statement, so the parameter takes done
// and the result sits unread while the test waits on held.
func TestReportedResultSentThroughPointerArgument(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	p := &done
	go func(out chan<- error) {
		out <- fetch(srv)
	}(*p)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: p points at spare at the go statement, so the parameter takes
// spare, and the test reads the result there before waiting on held.
func TestPassesResultSentThroughRepointedPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	p := &done
	p = &spare
	go func(out chan<- error) {
		out <- fetch(srv)
	}(*p)
	if err := <-spare; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Flagged: p points at spare at the go statement, so the parameter takes
// spare and the result sits unread while the test waits on held.
func TestReportedResultSentThroughRepointedPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	p := &done
	p = &spare
	go func(out chan<- error) {
		out <- fetch(srv)
	}(*p)
	<-held // want `goroutine that sends on spare`
	if err := <-spare; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the last repoint before the go statement points p at done,
// and the test reads done before waiting.
func TestPassesResultSentThroughPointerRepointedBack(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	p := &done
	p = &spare
	p = &done
	go func(out chan<- error) {
		out <- fetch(srv)
	}(*p)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Flagged: each pass points p at spare before its go statement, and the
// write at the end of the pass runs before the next pass repoints p.
func TestReportedResultSentThroughPointerRepointedEachPass(t *testing.T) {
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	var p *chan error
	for range 2 {
		held := make(chan struct{})
		srv := newFakeServer(func() { close(held) })
		p = &spare
		go func(out chan<- error) {
			out <- fetch(srv)
		}(*p)
		<-held // want `goroutine that sends on spare`
		if err := <-spare; err != nil {
			t.Fatal(err)
		}
		p = &done
	}
}

// Not flagged: the goroutine closes started through its parameter before
// anything can return.
func TestPassesStartedClosedThroughParameter(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		close(ready)
		done <- serve()
	}(started)
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the goroutine points its parameter at a new channel before
// sending, so nothing it sends reaches done.
func TestPassesReassignedParameter(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out = make(chan error, resultSlots)
		out <- fetch(srv)
	}(done)
	<-held
}

// Flagged: Go evaluates every case operand on entering the select, so the
// send case waits on held before the select can pick done.
func TestReportedSelectSendValueWaits(t *testing.T) {
	held := make(chan struct{})
	sink := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case err := <-done:
		t.Fatalf("serve ended before held fired: %v", err)
	case sink <- <-held: // want `receive`
	}
}

// Not flagged: the test closes held itself, so the receive returns at once.
func TestPassesBodyClosesHeld(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the deferred close runs only when the test returns, and the
// receive keeps it from returning.
func TestReportedDeferredClose(t *testing.T) {
	held := make(chan struct{})
	defer close(held)
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: Go evaluates the case operands in source order, so the select
// reads done before it waits on held.
func TestPassesSelectOperandsInSourceOrder(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	errs := make(chan error, resultSlots)
	sink := make(chan struct{}, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case errs <- <-done:
	case sink <- <-held:
	}
}

// Flagged: the range points ch at each channel in others, so the close never
// reaches held.
func TestReportedParameterReassignedByRange(t *testing.T) {
	held := make(chan struct{})
	others := []chan struct{}{make(chan struct{})}
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		for _, ch = range others {
			close(ch)
		}
		done <- serve()
	}(held)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: parentheses around the channel still name held.
func TestReportedParenthesizedChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-(held) // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the return in the callback ends the callback, not the
// goroutine, so the goroutine always closes started.
func TestPassesReturnInsideCallback(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		err := run(func() {
			if handshake() != nil {
				return
			}
			ping()
		})
		close(started)
		done <- err
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the callback can return before it closes held.
func TestReportedReturnInsideCallbackSkipsClose(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- run(func() {
			if handshake() != nil {
				return
			}
			close(held)
		})
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the default case runs when done is not ready, so the test waits
// on held with the result unread.
func TestReportedWaitInDefaultCase(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	default:
		<-held // want `receive`
	}
}

// Flagged: with no receiver ready, the select takes the default case and
// skips the send, so the test waits on held with the result unread.
func TestReportedSkippedSelectSend(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case held <- struct{}{}:
	default:
	}
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: inside its own case the send on held has been made, so the
// receive returns at once.
func TestPassesReceiveInsideSelectSendCase(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case held <- struct{}{}:
		<-held
	default:
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: Go reads done before it evaluates the index on the left, so
// the result is read before the test waits on held.
func TestPassesSelectAssignReadsResultFirst(t *testing.T) {
	held := make(chan int)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	results := map[int]error{}
	go func() {
		done <- fetch(srv)
	}()
	select {
	case results[<-held] = <-done:
	}
	if err := results[0]; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the goroutine sends its result on its parameter before it points
// the parameter elsewhere, so the result reaches done and sits unread.
func TestReportedParameterSendBeforeReassignment(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
		out = nil
	}(done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: Go runs only the case a select picks, so when it takes default
// the send reaches done with out unchanged, and the result sits unread.
func TestReportedSelectSiblingCaseReassignment(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			out <- serve()
		}
	}(done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the case clears out before it sends, so nothing the goroutine
// sends reaches done.
func TestPassesSelectSameCaseReassignment(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
		default:
			out = nil
			out <- serve()
		}
	}(done)
	<-held
}

// Flagged: parentheses around the channel the goroutine sends on still name
// done.
func TestReportedParenthesizedSendChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		(done) <- fetch(srv)
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: reaching the wait means the select took the default case, so done
// is still unread.
func TestReportedWaitAfterSelectDefault(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
		return
	default:
	}
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the case that leaves the select without reading done fails
// the test, so the wait runs only after the result was read.
func TestPassesOtherCaseEndsTest(t *testing.T) {
	held := make(chan struct{})
	timeout := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-timeout:
		t.Fatal("fetch did not finish")
	}
	<-held
}

// Not flagged: a select with one case cannot finish before its send, so held
// holds a value when the test waits on it.
func TestPassesSingleCaseSelectSend(t *testing.T) {
	held := make(chan bool, resultSlots)
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case held <- true:
	}
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the default case runs only when stop is not ready, so the close in
// the other case has not run and the test waits on held with the result
// unread.
func TestReportedCloseInSiblingCase(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case <-stop:
		close(held)
	default:
		<-held // want `receive`
	}
}

// Not flagged: the default case runs only when stop is not ready, so the
// goroutine in the other case never started and nothing sits unread in done.
func TestPassesGoroutineInSiblingCase(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	select {
	case <-stop:
		go func() {
			done <- fetch(srv)
		}()
	default:
		if err := fetch(srv); err != nil {
			t.Fatal(err)
		}
		<-held
	}
}

// Flagged: the goroutine that closes held starts only in the other case, so
// the default case waits on held with the result unread.
func TestReportedFiringGoroutineInSiblingCase(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case <-stop:
		go func() {
			close(held)
		}()
	default:
		<-held // want `receive`
	}
}

// Not flagged: parentheses around the closed channel still name held, so the
// receive returns at once.
func TestPassesParenthesizedClose(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close((held))
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: parentheses around close still call the builtin, so the receive
// returns at once.
func TestPassesParenthesizedCloseCallee(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	(close)(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: parentheses around the ranged channel still name done, so the
// result is read before the test waits on held.
func TestPassesParenthesizedRange(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for err := range done {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	<-held
}

// Flagged: parentheses around the argument still pass done, so the result
// the goroutine sends on its parameter sits unread.
func TestReportedParenthesizedArgument(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}((done))
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: parentheses around the assigned parameter still point it at a
// new channel, so nothing the goroutine sends reaches done.
func TestPassesParenthesizedReassignment(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		(out) = make(chan error, resultSlots)
		out <- fetch(srv)
	}(done)
	<-held
}

// Flagged: the default case skips close(held), so the test can wait on held
// with the result unread.
func TestReportedCloseInOneCase(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case <-stop:
		close(held)
	default:
	}
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the default case skips the goroutine that closes held, so the test
// can wait on held with the result unread.
func TestReportedFiringGoroutineInOneCase(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case <-stop:
		go func() {
			close(held)
		}()
	default:
	}
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: whichever case the select picks closes held, so the receive
// returns at once.
func TestPassesEveryCaseClosesHeld(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	select {
	case <-stop:
		close(held)
	default:
		close(held)
	}
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: each case that reads done returns, so the path that reaches held
// passes both defaults and leaves the result unread.
func TestReportedNestedSelectMayNotRead(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
		return
	default:
		select {
		case <-done:
			return
		default:
		}
	}
	<-held // want `receive`
}

// Not flagged: every path past both selects reads done or stops the test, so
// the result is read before the test waits on held.
func TestPassesNestedSelectReads(t *testing.T) {
	held := make(chan struct{})
	timeout := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	default:
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-timeout:
			t.Fatal("fetch did not finish")
		}
	}
	<-held
}

// Not flagged: the default case starts the loop over before the wait, so the
// test reaches held only after reading done.
func TestPassesContinueSkipsWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			continue
		}
		<-held
		return
	}
}

// Not flagged: the labeled continue starts the outer loop over before the
// wait, so the test reaches held only after reading done.
func TestPassesLabeledContinueSkipsWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
Outer:
	for {
		for range resultSlots {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			default:
				continue Outer
			}
		}
		<-held
		return
	}
}

// Flagged: the continue starts over a loop that ends before the wait, so the
// test can reach held without reading done.
func TestReportedContinueOutsideWaitLoop(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for range resultSlots {
		select {
		case <-done:
		default:
			continue
		}
	}
	<-held // want `receive`
}

// Not flagged: the labeled break ends the outer loop before the wait, so the
// test reaches held only after reading done.
func TestPassesLabeledBreakSkipsWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
Outer:
	for {
		for range resultSlots {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			default:
				break Outer
			}
		}
		<-held
		return
	}
}

// Flagged: the labeled break ends a loop that sits before the wait, so the
// test can reach held without reading done.
func TestReportedLabeledBreakOutsideWaitLoop(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
Outer:
	for range resultSlots {
		select {
		case <-done:
		default:
			break Outer
		}
	}
	<-held // want `receive`
}

// Not flagged: the case that starts the goroutine returns, so the test
// reaches held only through the default case, which started nothing.
func TestPassesStartingCaseReturns(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	select {
	case <-stop:
		go func() {
			done <- fetch(srv)
		}()
		return
	default:
		if err := fetch(srv); err != nil {
			t.Fatal(err)
		}
	}
	<-held
}

// Not flagged: the case that starts the goroutine reads done, and the default
// case started nothing, so no result sits unread at the wait.
func TestPassesStartingCaseReadsResult(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	select {
	case <-stop:
		go func() {
			done <- fetch(srv)
		}()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	default:
		if err := fetch(srv); err != nil {
			t.Fatal(err)
		}
	}
	<-held
}

// Flagged: the case that starts the goroutine goes on to the wait without
// reading done.
func TestReportedStartingCaseSkipsRead(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	select {
	case <-stop:
		go func() {
			done <- fetch(srv)
		}()
	default:
		if err := fetch(srv); err != nil {
			t.Fatal(err)
		}
	}
	<-held // want `receive`
}

// Flagged: the case that starts the goroutine starts the loop over, so a
// later pass can take the default case and wait on held with done unread.
func TestReportedStartingCaseContinues(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	for {
		select {
		case <-stop:
			go func() {
				done <- fetch(srv)
			}()
			continue
		default:
		}
		<-held // want `receive`
		return
	}
}

// Flagged: an earlier pass can take the case that starts the goroutine and
// start the loop over, so a later pass waits on held in the default case with
// done unread.
func TestReportedStartedOnEarlierPass(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			continue
		default:
			<-held // want `receive`
		}
	}
}

// Not flagged: range resultSlots runs one pass, so the case that starts the
// goroutine never leads to a later pass that waits on held in the default case.
func TestPassesStartedOnOnlyPass(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots {
		select {
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			continue
		default:
			<-held
		}
	}
}

// Not flagged: the case that starts the goroutine returns, so no later pass
// runs and the default case waits on held with nothing started.
func TestPassesStartingCaseReturnsBeforeDefaultWait(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots {
		select {
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			return
		default:
			if err := fetch(srv); err != nil {
				t.Fatal(err)
			}
			<-held
		}
	}
}

// Not flagged: the case that starts the goroutine returns, so no later pass
// runs and only the default case, which started nothing, reaches held.
func TestPassesStartingCaseReturnsInLoop(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	for range resultSlots {
		select {
		case <-stop:
			go func() {
				done <- fetch(srv)
			}()
			return
		default:
			if err := fetch(srv); err != nil {
				t.Fatal(err)
			}
		}
		<-held
	}
}

// Not flagged: each pass that starts the goroutine reads done before the next
// pass, and the default case starts nothing, so no result sits unread at the
// wait.
func TestPassesStartingCaseReadsResultInLoop(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	for range resultSlots {
		select {
		case <-stop:
			go func() {
				done <- fetch(srv)
			}()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		default:
			if err := fetch(srv); err != nil {
				t.Fatal(err)
			}
		}
		<-held
	}
}

// Not flagged: one case reads done and the other closes held, so no path
// reaches the wait with done unread and held still open.
func TestPassesOneCaseReadsOtherCloses(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	default:
		close(held)
	}
	<-held
}

// Not flagged: the labeled break ends the outer select before the wait, so
// the test reaches held only after reading done.
func TestPassesLabeledSelectBreakSkipsWait(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	start <- struct{}{}
Outer:
	select {
	case <-start:
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			break Outer
		}
		<-held
	}
}

// Not flagged: the labeled break ends the switch before the wait, so the test
// reaches held only after reading done.
func TestPassesLabeledSwitchBreakSkipsWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
Outer:
	switch {
	case !testing.Short():
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			break Outer
		}
		<-held
	}
}

// Not flagged: the labeled break ends the type switch before the wait, so the
// test reaches held only after reading done.
func TestPassesLabeledTypeSwitchBreakSkipsWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	var source any = srv
Outer:
	switch source.(type) {
	case *fakeServer:
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
			break Outer
		}
		<-held
	}
}

// Flagged: the default case comes first in the source, but an earlier pass can
// still take the case that starts the goroutine and start the loop over, so a
// later pass waits on held with done unread.
func TestReportedStartedOnEarlierPassDefaultFirst(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		default:
			<-held // want `receive`
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			continue
		}
	}
}

// Not flagged: the default case comes first in the source, and the case that
// starts the goroutine returns, so no later pass waits on held.
func TestPassesStartingCaseReturnsAfterDefaultWait(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots {
		select {
		default:
			if err := fetch(srv); err != nil {
				t.Fatal(err)
			}
			<-held
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			return
		}
	}
}

// Flagged: the inner select can take its default while done is still empty
// and start the loop over, so a later pass waits on held with done unread.
func TestReportedInnerSelectContinues(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			default:
				continue
			}
		default:
			<-held // want `receive`
		}
	}
}

// Not flagged: the inner select's default case returns, so a pass that starts
// the goroutine reads done or ends the test before the loop comes around.
func TestPassesInnerSelectReturns(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			default:
				return
			}
		default:
			<-held
		}
	}
}

// Flagged: the inner select's default starts the loop over and skips the
// return after it, so a later pass waits on held with done unread.
func TestReportedInnerSelectContinuesBeforeReturn(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			default:
				continue
			}
			return
		default:
			<-held // want `receive`
		}
	}
}

// Not flagged: the default case reads done before it waits on held, so a
// later pass reads the result an earlier pass started before the wait.
func TestPassesStartedOnEarlierPassReadsFirst(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		default:
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			<-held
		case <-start:
			go func() {
				done <- fetch(srv)
			}()
			continue
		}
	}
}

// Not flagged: the goroutine an earlier pass starts closes held before it
// reports, so a later pass waiting on held finds it closed.
func TestPassesStartedWorkerClosesHeld(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		default:
			<-held
		case <-start:
			go func() {
				close(held)
				done <- serve()
			}()
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the loop breaks right after starting the goroutine, so no
// later pass receives from jobs with done unread.
func TestPassesBreakAfterLaunch(t *testing.T) {
	jobs := make(chan *fakeServer, resultSlots)
	enqueue := func(job *fakeServer) { jobs <- job }
	enqueue(newFakeServer(ping))
	done := make(chan error, resultSlots)
	for {
		job := <-jobs
		go func() {
			done <- fetch(job)
		}()
		break
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A continue outside the select can retry serve, but the case that starts
// the worker returns before reaching it.
func TestPassesContinueOutsideReturningSelect(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for {
		if !testing.Short() {
			select {
			default:
				<-held
				return
			case <-start:
				go func() { done <- serve() }()
				return
			}
		}
		if err := serve(); err != nil {
			continue
		}
		return
	}
}

// Flagged: the body closes held and then replaces it with a new channel, so
// the wait reads a channel nothing closes while done sits unread.
func TestReportedHeldReplacedAfterClose(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close(held)
	held = make(chan struct{})
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the body closes the new channel after replacing held, so the
// wait finds it closed.
func TestPassesHeldClosedAgainAfterReplace(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close(held)
	held = make(chan struct{})
	close(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: only the case that returns replaces held, so the wait reads
// the channel the body closed.
func TestPassesHeldReplacedInReturningCase(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close(held)
	select {
	case <-stop:
		held = make(chan struct{})
		return
	default:
	}
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the case that reads done replaces held as its last statement,
// so the default keeps the closed channel and the other path has read the
// result.
func TestPassesHeldReplacedLastInReadingCase(t *testing.T) {
	held := make(chan struct{})
	fallback := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close(held)
	close(fallback)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		held = fallback
	default:
	}
	<-held
}

// Flagged: the pass that starts the worker closes held and then replaces it
// before the continue, so a later pass waits on the new channel with done
// unread.
func TestReportedHeldReplacedBeforeContinue(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		default:
			<-held // want `receive`
		case <-start:
			go func() {
				done <- serve()
			}()
			close(held)
			held = make(chan struct{})
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the pass that starts the worker closes held and then replaces it
// at the end of the pass, so the next pass waits on the new channel with done
// unread.
func TestReportedHeldReplacedAtEndOfPass(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		case <-start:
			go func() {
				done <- serve()
			}()
			close(held)
			held = make(chan struct{})
		default:
			<-held // want `receive`
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the pass that starts the worker closes the new channel after
// replacing held, so a later pass finds it closed.
func TestPassesHeldClosedAgainBeforeContinue(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		default:
			<-held
		case <-start:
			go func() {
				done <- serve()
			}()
			close(held)
			held = make(chan struct{})
			close(held)
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the pass that starts the worker also starts a goroutine that
// closes held, so a later pass waiting on held finds it closed.
func TestPassesSecondWorkerClosesHeld(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		default:
			<-held
		case <-start:
			go func() {
				done <- serve()
			}()
			go func() { close(held) }()
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the inner select can take its default and skip the goroutine that
// closes held, so a later pass waits on held with done unread.
func TestReportedSecondWorkerOnOneCase(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		default:
			<-held // want `receive`
		case <-start:
			go func() {
				done <- serve()
			}()
			select {
			case <-stop:
				go func() { close(held) }()
			default:
			}
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the loop returns right after starting the goroutine, so no
// later pass receives from jobs with done unread.
func TestPassesReturnAfterLaunch(t *testing.T) {
	jobs := make(chan *fakeServer, resultSlots)
	enqueue := func(job *fakeServer) { jobs <- job }
	enqueue(newFakeServer(ping))
	done := make(chan error, resultSlots)
	for {
		job := <-jobs
		go func() {
			done <- fetch(job)
		}()
		return
	}
}

// Flagged: the continue before the return starts another pass, which waits on
// jobs with done unread.
func TestReportedContinueBeforeReturnAfterLaunch(t *testing.T) {
	jobs := make(chan *fakeServer, resultSlots)
	enqueue := func(job *fakeServer) { jobs <- job }
	enqueue(newFakeServer(ping))
	done := make(chan error, resultSlots)
	for {
		job := <-jobs // want `receive`
		go func() {
			done <- fetch(job)
		}()
		if testing.Short() {
			continue
		}
		return
	}
}

// Flagged: the break ends only the inner loop, so the outer loop's second
// pass waits on held with the first pass's result unread in done.
func TestReportedInnerBreakOuterLoop(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	for i := range 2 {
		for {
			if i == 1 {
				<-held // want `receive`
			}
			go func() {
				done <- serve()
			}()
			break
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the return right after the launch ends the function, so the
// outer loop never starts a second pass that waits on held.
func TestPassesInnerReturnOuterLoop(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	for i := range 2 {
		for {
			if i == 1 {
				<-held
			}
			go func() {
				done <- serve()
			}()
			return
		}
	}
}

// Not flagged: the labeled break ends the outer loop too, so no later pass
// waits on held.
func TestPassesLabeledBreakOuterLoop(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
outer:
	for i := range 2 {
		for {
			if i == 1 {
				<-held
			}
			go func() {
				done <- serve()
			}()
			break outer
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the go statement passed the original done, so reading the
// replacement channel leaves the worker's result unread while the test waits
// on held.
func TestReportedReadOfReplacedResult(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	done = make(chan error)
	close(done)
	<-done
	<-held // want `receive`
}

// Flagged: the go statement passed the original done, so the wait on done
// reads the replacement channel, which nothing fires, while the worker's
// result sits unread on the original.
func TestReportedWaitOnReplacedResultChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	done = make(chan error)
	<-done // want `save that channel in another variable before replacing done and receive from it`
	<-held // want `save the channel done held at launch and select on it and held`
}

// Not flagged: saved keeps the channel the go statement passed, so the
// receive from saved reads the worker's result after done gets a new one.
func TestPassesWaitOnSavedResultChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	saved := done
	done = make(chan error)
	<-saved
	<-held
}

// Flagged: done is send-only, so a select on it would not compile, and the
// diagnostic asks for a channel the test can receive the result from.
func TestReportedSendOnlyResultChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan<- error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-held // want `receive both in one select; Go rejects a receive from done, so keep a receive-capable channel for the result to select on`
}

// Flagged: done is send-only and gets a new channel after launch, so saving
// the launch channel still leaves nothing the test can receive from.
func TestReportedReplacedSendOnlyResultChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan<- error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	done = make(chan<- error)
	<-held // want `select on it and held; Go rejects a receive from done, so keep a receive-capable channel for the result to select on`
}

// Flagged: saved copies done after it got a new channel, so the receive waits
// on a channel no worker sends on.
func TestReportedWaitOnSaveAfterReplacement(t *testing.T) {
	srv := newFakeServer(func() {})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	done = make(chan error)
	saved := done
	<-saved // want `save the channel done held at launch and select on it and saved`
}

// Not flagged: the test reads the worker's result from the original done
// before giving done a new channel.
func TestPassesResultReadBeforeReplacement(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	done = make(chan error)
	close(done)
	<-done
	<-held
}

// Flagged: Go runs the post statement after the body, so the first pass waits
// on held before the post reads done, and a fetch that fails before the server
// closes held leaves its result unread.
func TestReportedPostReceiveRunsAfterBody(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan bool, resultSlots)
	go func() {
		done <- fetch(srv) == nil
	}()
	for more := true; more; more = <-done {
		<-held // want `receive`
	}
}

// Flagged: the first pass passes the original done to the worker and then
// gives done a closed channel before the continue, so the second pass reads
// the replacement and waits on held with the worker's result unread.
func TestReportedReplacedResultAcrossContinue(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	for pass := range resultSlots + 1 {
		if pass > 0 {
			<-done
			<-held // want `receive`
			break
		}
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
		done = make(chan error)
		close(done)
		continue
	}
}

// Not flagged: the first pass gives done a new channel before passing it to
// the worker, so the second pass reads the channel the worker sends on.
func TestPassesResultReplacedBeforeLaunch(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	for pass := range resultSlots + 1 {
		if pass > 0 {
			<-done
			<-held
			break
		}
		done = make(chan error, resultSlots)
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
		continue
	}
}

// Flagged: Go runs the post statement after the body, so the first pass blocks
// on held before the post sends on it, with the worker's result unread on done.
func TestReportedPostSendRunsAfterBody(t *testing.T) {
	held := make(chan bool, resultSlots)
	srv := newFakeServer(func() {})
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for ; ; held <- true {
		<-held // want `receive`
	}
}

// Not flagged: the post statement sends on held after each pass, so the pass
// after the one that started the worker finds held made.
func TestPassesPostSendBeforeNextPass(t *testing.T) {
	held := make(chan bool, resultSlots)
	srv := newFakeServer(func() {})
	done := make(chan error, resultSlots)
	for pass := 0; ; held <- true {
		if pass > 0 {
			<-held
			break
		}
		go func() {
			done <- fetch(srv)
		}()
		pass++
	}
}

// Not flagged: the post statement reads done after each pass, so a later pass
// waits on held only after receiving the previous worker's result.
func TestPassesPostReceiveBeforeNextPass(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan bool, resultSlots)
	for pass, more := 0, true; more; pass, more = pass+1, <-done {
		if pass > 0 {
			<-held
		}
		go func() {
			done <- fetch(srv) == nil
		}()
	}
}

// Not flagged: a continue runs the post statement too, so the next pass waits
// on held only after the post reads the worker's result. The return keeps the
// closing brace off every path, leaving the continue as the only way on.
func TestPassesPostReceiveAfterContinue(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan bool, resultSlots)
	for pass, more := 0, true; more; pass, more = pass+1, <-done {
		if pass > 0 {
			<-held
		}
		go func() {
			done <- fetch(srv) == nil
		}()
		if pass < resultSlots {
			continue
		}
		return
	}
}

// Flagged: the break ends the loop before Go runs the post statement, so the
// post never reads done and the test waits on held with the worker's result
// unread.
func TestReportedBreakSkipsPostReceive(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for ; ; <-done {
		break
	}
	<-held // want `receive`
}

// Flagged: the break ends the loop before Go runs the post statement, so the
// post never sends on held and the test blocks on it with the worker's result
// unread on done.
func TestReportedBreakSkipsPostSend(t *testing.T) {
	held := make(chan bool, resultSlots)
	srv := newFakeServer(func() {})
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for ; ; held <- true {
		break
	}
	<-held // want `receive`
}

// Not flagged: with no break, the loop ends only when its condition fails,
// which Go checks after the post statement reads done, so the test waits on
// held after receiving the worker's result.
func TestPassesPostReceiveBeforeLoopExit(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for pass := 0; pass < 1; pass, _ = pass+1, <-done {
	}
	<-held
}

// Not flagged: Go runs the post statement after the body, so the test reads
// the worker's result from the original done before the post gives done a new
// value.
func TestPassesPostReassignmentAfterRead(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	for ; ; done = nil {
		<-done
		<-held
		break
	}
}

// Not flagged: Go evaluates the condition before each pass, so the second pass
// waits on held only after the condition reads the first pass's worker result.
func TestPassesConditionReceiveBeforeNextPass(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan bool, resultSlots)
	done <- true
	for pass := 0; <-done; pass++ {
		if pass > 0 {
			<-held
		}
		go func() {
			done <- fetch(srv) == nil
		}()
	}
}

// Flagged: more starts false, and Go runs the post statement only after a
// pass, so the loop never reads done and the test waits on held with the
// worker's result unread.
func TestReportedFalseConditionSkipsPostReceive(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	var more bool
	for ; more; <-done {
	}
	<-held // want `receive`
}

// Flagged: more starts false, so Go never runs the post statement that sends
// on held, and the test blocks on it with the worker's result unread on done.
func TestReportedFalseConditionSkipsPostSend(t *testing.T) {
	held := make(chan bool, resultSlots)
	srv := newFakeServer(func() {})
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	var more bool
	for ; more; held <- true {
	}
	<-held // want `receive`
}

// Not flagged: the worker starts inside the body, so a path that started it
// finished that pass and ran the post statement that reads done before the
// loop ended.
func TestPassesPostReceiveAfterLaunchInBody(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan error, resultSlots)
	for more := srv != nil; more; more = <-done != nil {
		go func() {
			done <- fetch(srv)
		}()
	}
	<-held
}

// Flagged: the first pass passes the original done to the worker, and the
// post statement then gives done a closed channel, so the second pass reads
// the replacement and waits on held with the worker's result unread.
func TestReportedPostReplacesBoundResult(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	closedDone := make(chan error)
	close(closedDone)
	for pass := 0; ; done = closedDone {
		if pass > 0 {
			<-done
			<-held // want `receive`
			break
		}
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
		pass++
	}
}

// Flagged: c takes the channel the go statement passed before the worker
// clears out, so the worker still sends this pass's result on the original
// done. The post statement then replaces done, and the second pass waits on
// held with that result unread.
func TestReportedPostReplacesBoundSavedResult(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	closedDone := make(chan error)
	close(closedDone)
	for pass := 0; ; done = closedDone {
		if pass > 0 {
			<-done
			<-held // want `receive`
			break
		}
		go func(out chan<- error) {
			c := out
			out = nil
			c <- fetch(srv)
		}(done)
		pass++
	}
}

// Flagged: sink copies c, which took the channel the go statement passed
// before the worker clears out, so this pass's result still lands on the
// original done. The post statement then replaces done, and the second pass
// waits on held with that result unread.
func TestReportedPostReplacesBoundResultThroughCopyOfSave(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	closedDone := make(chan error)
	close(closedDone)
	for pass := 0; ; done = closedDone {
		if pass > 0 {
			<-done
			<-held // want `receive`
			break
		}
		go func(out chan<- error) {
			c := out
			sink := c
			out = nil
			sink <- fetch(srv)
		}(done)
		pass++
	}
}

// Not flagged: ranging over done receives before every pass, so the second
// pass waits on held only after reading the first pass's worker result. The
// buffered value starts the first pass.
func TestPassesRangeReceiveBeforeNextPass(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan error, resultSlots)
	done <- nil
	var pass int
	for range done {
		if pass > 0 {
			<-held
			return
		}
		go func() {
			done <- fetch(srv)
		}()
		pass++
	}
}

// Flagged: a and b hold a bool and a string, so a == b is false and Go never
// runs the post statement that reads done. The test waits on held with the
// worker's result unread.
func TestReportedInterfaceConditionSkipsPostReceive(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	var a, b any
	for a, b = true, "ready"; a == b; <-done {
	}
	<-held // want `receive`
}

// Flagged: n starts at 2, so n += 1 leaves it at 3 and the condition fails
// before the first pass. Go never runs the post statement that reads done, and
// the test waits on held with the worker's result unread.
func TestReportedCompoundInitSkipsPostReceive(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	n := 2
	for n += 1; n == 1; <-done {
	}
	<-held // want `receive`
}

// Not flagged: the worker starts inside the body, so a path that started it
// finished that pass and ran the post statement that sends on held before the
// loop ended.
func TestPassesPostSendAfterLaunchInBody(t *testing.T) {
	held := make(chan bool, resultSlots)
	srv := newFakeServer(func() {})
	done := make(chan error, resultSlots)
	for more := srv != nil; more; held <- true {
		go func() {
			done <- fetch(srv)
		}()
		more = false
	}
	<-held
}

// Flagged: Go evaluates the range expression once, so every pass reads the
// channel done held when the loop started. The first pass hands the worker a
// replacement, and the second pass reads the other buffered value and waits on
// held with the worker's result unread.
func TestReportedRangeKeepsLoopEntryChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots+1)
	done <- nil
	done <- nil
	var pass int
	for range done {
		if pass > 0 {
			<-held // want `receive`
			return
		}
		done = make(chan error, resultSlots)
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
		pass++
	}
}

// Flagged: first skips the receive from held on the first pass, and Go checks
// the condition again before the next pass, so the test waits on held with
// the first pass's worker result unread on done.
func TestReportedConditionWaitAfterFirstPass(t *testing.T) {
	held := make(chan bool)
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	for first := true; first || <-held; first = false { // want `receive`
		go func() {
			done <- fetch(srv)
		}()
	}
}

// Not flagged: each pass reads its worker's result before Go checks the
// condition again, so the wait on held never leaves a result unread.
func TestPassesConditionWaitAfterResultRead(t *testing.T) {
	held := make(chan bool, resultSlots)
	srv := newFakeServer(func() { held <- false })
	done := make(chan error, resultSlots)
	for first := true; first || <-held; first = false {
		go func() {
			done <- fetch(srv)
		}()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// Not flagged: the return right after done = nil ends the test, so the
// assignment reaches no later worker and the range still reads each result.
func TestPassesRangeAssignmentBeforeReturn(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan error, resultSlots)
	done <- nil
	var pass int
	for range done {
		if pass > 0 {
			<-held
			done = nil
			return
		}
		go func() {
			done <- fetch(srv)
		}()
		pass++
	}
}

// Not flagged: the break right after done = nil ends the range, so the
// assignment reaches no later worker and the range still reads each result.
func TestPassesRangeAssignmentBeforeBreak(t *testing.T) {
	held := make(chan struct{}, resultSlots)
	srv := newFakeServer(func() { held <- struct{}{} })
	done := make(chan error, resultSlots)
	done <- nil
	var pass int
	for range done {
		if pass > 0 {
			<-held
			done = nil
			break
		}
		go func() {
			done <- fetch(srv)
		}()
		pass++
	}
}

// Flagged: the continue between the assignment and the return starts another
// pass, and Go evaluates the range expression once, so the second pass reads
// the other buffered value and waits on held with the worker's result unread
// on the replacement.
func TestReportedRangeContinueSkipsReturnAfterAssignment(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots+1)
	done <- nil
	done <- nil
	var pass int
	for range done {
		if pass > 0 {
			<-held // want `receive`
			return
		}
		done = make(chan error, resultSlots)
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
		pass++
		if pass > 0 {
			continue
		}
		return
	}
}

// Flagged: the break leaves the select before the default case's return, so
// the test reaches held with the worker's result unread.
func TestReportedBreakSkipsDefaultReturn(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
	default:
		if retry {
			break
		}
		return
	}
	<-held // want `receive`
}

// Flagged: the labeled break names the select, so it skips the default case's
// return the same way.
func TestReportedLabeledBreakSkipsDefaultReturn(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
pick:
	select {
	case <-done:
	default:
		if retry {
			break pick
		}
		return
	}
	<-held // want `receive`
}

// Not flagged: the break ends the inner loop, so the default case still
// returns before held.
func TestPassesInnerBreakBeforeDefaultReturn(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
	default:
		for range resultSlots {
			if retry {
				break
			}
			ping()
		}
		return
	}
	<-held
}

// Flagged: Go runs the post statement out = nil after the pass, so the worker
// sends its result on done first and the test waits on held with it unread.
func TestReportedPostAssignmentAfterParamSend(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		for ; out != nil; out = nil {
			out <- fetch(srv)
		}
	}(done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the body gives out a new channel before the send, so the
// worker never reports on done, and the post statement running later does
// not change that.
func TestPassesBodyAssignmentBeforeParamSend(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		for ; out != nil; out = nil {
			out = make(chan error, resultSlots)
			out <- fetch(srv)
		}
	}(done)
	<-held
}

// Flagged: the labeled break ends the loop instead of the select, so it skips
// the default case's return and reaches held after the loop with the worker's
// result unread.
func TestReportedOuterBreakSkipsDefaultReturn(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
outer:
	for range resultSlots {
		select {
		case <-done:
		default:
			if retry {
				break outer
			}
			return
		}
	}
	<-held // want `receive`
}

// Flagged: the labeled continue skips the default case's return and starts no
// second pass, so the loop ends and held runs with the worker's result unread.
func TestReportedOuterContinueSkipsDefaultReturn(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
outer:
	for range resultSlots {
		select {
		case <-done:
		default:
			if retry {
				continue outer
			}
			return
		}
	}
	<-held // want `receive`
}

// Not flagged: the labeled break ends the loop that holds held, so the default
// case leaves before the wait either way.
func TestPassesOuterBreakPastHeld(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
outer:
	for range resultSlots {
		select {
		case <-done:
		default:
			if retry {
				break outer
			}
			return
		}
		<-held
	}
}

// Flagged: the break leaves the select before the default case reads done, so
// that read does not cover the path to held.
func TestReportedBreakSkipsDefaultRead(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
	default:
		if retry {
			break
		}
		<-done
	}
	<-held // want `receive`
}

// Not flagged: the default case reads done before its break, so every path to
// held reads the worker's result.
func TestPassesDefaultReadBeforeBreak(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
	default:
		<-done
		if retry {
			break
		}
		ping()
	}
	<-held
}

// Flagged: Go runs the post statement close(out) after the body gives out a
// new channel, so the worker closes spare instead of held and the test waits
// on held with done unread.
func TestReportedPostCloseAfterParamReassignment(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- struct{}) {
		spare := make(chan struct{})
		for pass := 0; pass < 1; close(out) {
			out = spare
			pass++
		}
		done <- serve()
	}(held)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: nothing gives out a new channel, so the post statement closes
// held after the first pass.
func TestPassesPostCloseOfParam(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- struct{}) {
		for pass := 0; pass < 1; close(out) {
			pass++
		}
		done <- serve()
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the loop revisits the select after the swap case gives ready a new
// channel, so the default case on the next pass closes spare instead of held
// and the test waits on held with done unread.
func TestReportedSelectCaseWriteBeforeLoopRevisit(t *testing.T) {
	const swaps = 1
	held := make(chan struct{})
	swap := make(chan struct{}, swaps)
	swap <- struct{}{}
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		spare := make(chan struct{})
		for {
			select {
			case <-swap:
				ready = spare
			default:
				close(ready)
				done <- serve()
				return
			}
		}
	}(held)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the default case comes first in the source, but the loop still
// revisits the select after the swap case gives ready a new channel, so the
// default case on that pass closes spare instead of held.
func TestReportedSelectCaseWriteAfterCloseBeforeLoopRevisit(t *testing.T) {
	const swaps = 1
	held := make(chan struct{})
	swap := make(chan struct{}, swaps)
	swap <- struct{}{}
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		spare := make(chan struct{})
		for {
			select {
			default:
				close(ready)
				done <- serve()
				return
			case <-swap:
				ready = spare
			}
		}
	}(held)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the swap case returns after giving ready a new channel, so the
// loop never brings the default case back once ready changes, and the default
// case closes held.
func TestPassesSelectCaseWriteThenReturnInLoop(t *testing.T) {
	held := make(chan struct{})
	swap := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		spare := make(chan struct{})
		for {
			select {
			default:
				close(ready)
				done <- serve()
				return
			case <-swap:
				ready = spare
				return
			}
		}
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: Go runs the deferred close only as the goroutine returns, after the
// body gives ch a new channel, so the worker closes spare instead of held and
// the test waits on held with done unread.
func TestReportedDeferredCloseAfterParamReassignment(t *testing.T) {
	held := make(chan struct{})
	spare := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		defer func() { close(ch) }()
		ch = spare
		done <- serve()
	}(held)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: nothing gives ch a new channel, so the deferred close reaches
// held as the goroutine returns.
func TestPassesDeferredCloseOfParam(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		defer func() { close(ch) }()
		done <- serve()
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: each pass makes a new held, so the worker an earlier pass started
// closes the old channel and a later pass waits on the new one with done
// unread.
func TestReportedNextPassRemakesHeld(t *testing.T) {
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		held := make(chan struct{})
		select {
		default:
			<-held // want `receive`
		case <-start:
			go func() {
				close(held)
				done <- serve()
			}()
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: each pass gives held a new channel, so the worker an earlier pass
// started closes the channel it was passed and a later pass waits on the new
// one with done unread.
func TestReportedNextPassReassignsHeld(t *testing.T) {
	var held chan struct{}
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		held = make(chan struct{})
		select {
		default:
			<-held // want `receive`
		case <-start:
			go func(out chan<- struct{}) {
				close(out)
				done <- serve()
			}(held)
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the post statement gives held a new channel before the next pass,
// so the worker closes the old one and that pass waits with done unread.
func TestReportedPostRemakesHeld(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for pass := 0; pass <= resultSlots; pass, held = pass+1, make(chan struct{}) {
		select {
		default:
			<-held // want `receive`
		case <-start:
			go func(out chan<- struct{}) {
				close(out)
				done <- serve()
			}(held)
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: each pass's held names the same channel, so the worker an
// earlier pass started closes the one a later pass waits on.
func TestPassesEachPassCopiesHeld(t *testing.T) {
	shared := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		held := shared
		select {
		default:
			<-held
		case <-start:
			go func() {
				close(held)
				done <- serve()
			}()
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the continue starts a loop with no condition over, so only the
// case that reads done goes on to held.
func TestPassesEndlessLoopContinueBeforeReturn(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
outer:
	for {
		select {
		case <-done:
			break outer
		default:
			if retry {
				continue
			}
			return
		}
	}
	<-held
}

// Not flagged: the default case ends in a continue of a loop with no
// condition, so it never goes on to held.
func TestPassesEndlessLoopContinueEndsCase(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
outer:
	for {
		select {
		case <-done:
			break outer
		default:
			continue
		}
	}
	<-held
}

// Flagged: the continue starts the next pass, which can break above the
// select, so the default case goes on to held with done unread.
func TestReportedEndlessLoopBreakBeforeSelect(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	var stop bool
	go func() {
		done <- fetch(srv)
	}()
outer:
	for {
		if stop {
			break
		}
		select {
		case <-done:
			break outer
		default:
			stop = true
			continue
		}
	}
	<-held // want `receive`
}

// Not flagged: the break below the select runs only after a pass has run the
// select, so the default case's continue never reaches it with done unread.
func TestPassesEndlessLoopBreakAfterSelect(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for {
		select {
		case <-done:
		default:
			continue
		}
		break
	}
	<-held
}

// Flagged: the loop's condition can end it after the continue, so the default
// case goes on to held with done unread.
func TestReportedConditionLoopContinueBeforeReturn(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func() {
		done <- fetch(srv)
	}()
outer:
	for pass := 0; pass < resultSlots; pass++ {
		select {
		case <-done:
			break outer
		default:
			if retry {
				continue
			}
			return
		}
	}
	<-held // want `receive`
}

// Flagged: the local panic returns like any other call, so the default case
// goes on to held with done unread.
func TestReportedShadowedPanicInDefault(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	panic := func(string) {}
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
	default:
		panic("pending")
	}
	<-held // want `receive`
}

// Not flagged: the built-in panic ends the default case, so only the case that
// reads done goes on to held.
func TestPassesBuiltinPanicInDefault(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	select {
	case <-done:
	default:
		panic("pending")
	}
	<-held
}

// Flagged: a reset token from the first pass gives held a new channel on the
// second pass, so the worker closes the old one and that pass waits on the new
// one with done unread.
func TestReportedNextPassResetsHeld(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	reset := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		case <-reset:
			held = make(chan struct{})
		default:
		}
		select {
		default:
			<-held // want `receive`
		case <-start:
			go func(out chan<- struct{}) {
				close(out)
				done <- serve()
			}(held)
			reset <- struct{}{}
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the case that gives held a new channel closes it too, and the
// default case keeps the channel the worker closes.
func TestPassesNextPassResetClosesHeld(t *testing.T) {
	held := make(chan struct{})
	start := make(chan struct{}, resultSlots)
	reset := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	for range resultSlots + 1 {
		select {
		case <-reset:
			held = make(chan struct{})
			close(held)
		default:
		}
		select {
		default:
			<-held
		case <-start:
			go func(out chan<- struct{}) {
				close(out)
				done <- serve()
			}(held)
			reset <- struct{}{}
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: each pass declares its own done, so the second pass closes and
// reads a new channel and waits on held with the first worker's result unread.
func TestReportedResultDeclaredEachPass(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	for pass := range resultSlots + 1 {
		done := make(chan error, resultSlots)
		if pass > 0 {
			close(done)
			<-done
			<-held // want `receive`
			break
		}
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
	}
}

// Flagged: each pass makes a new done, so the second pass waits on a channel
// no worker sends on while the first pass's result sits on the old one.
func TestReportedWaitOnResultDeclaredEachPass(t *testing.T) {
	srv := newFakeServer(ping)
	for pass := range resultSlots + 1 {
		done := make(chan error, resultSlots)
		if pass > 0 {
			<-done // want `save that channel in another variable before replacing done and receive from it`
			break
		}
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
	}
}

// Flagged: the pass gives done a new channel after the go statement passed
// the old one, so the second pass waits on a channel no worker sends on.
func TestReportedWaitOnResultReplacedLaterInPass(t *testing.T) {
	srv := newFakeServer(ping)
	done := make(chan error, resultSlots)
	for pass := range resultSlots + 1 {
		if pass > 0 {
			<-done // want `save that channel in another variable before replacing done and receive from it`
			break
		}
		go func(out chan<- error) {
			out <- fetch(srv)
		}(done)
		done = make(chan error)
	}
}

// Not flagged: done keeps the channel the worker sends on, so the second pass
// reads the first pass's result.
func TestPassesWaitOnSameResultLaterPass(t *testing.T) {
	srv := newFakeServer(ping)
	done := make(chan error, resultSlots)
	for pass := range resultSlots + 1 {
		if pass > 0 {
			<-done
			break
		}
		go func() {
			done <- fetch(srv)
		}()
	}
}

// Not flagged: t.Fatal stops the test right after starting the goroutine, so
// no later pass receives from jobs with done unread.
func TestPassesFatalAfterLaunch(t *testing.T) {
	jobs := make(chan *fakeServer, resultSlots)
	enqueue := func(job *fakeServer) { jobs <- job }
	enqueue(newFakeServer(ping))
	done := make(chan error, resultSlots)
	for {
		job := <-jobs
		go func() {
			done <- fetch(job)
		}()
		t.Fatal("stop")
	}
}

// Not flagged: the break leaves the loop right after starting the goroutine,
// so Go never runs the post statement that waits on held.
func TestPassesBreakSkipsPostReceive(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	for ; ; <-held {
		go func() {
			done <- serve()
		}()
		break
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the default case restarts the inner loop, whose next pass can
// continue the outer loop above the select. The outer loop runs one pass, so
// that goes on to held with done unread.
func TestReportedEndlessLoopContinueOuterBeforeSelect(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	var retry bool
	go func() {
		done <- fetch(srv)
	}()
outer:
	for range resultSlots {
		for {
			if retry {
				continue outer
			}
			select {
			case <-done:
				break outer
			default:
				retry = true
				continue
			}
		}
	}
	<-held // want `receive`
}

// Not flagged: the continue above the select starts an outer loop with no
// condition over, which comes back to the select, so only the case that reads
// done goes on to held.
func TestPassesEndlessLoopContinueOuterRestarts(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	var retry bool
	go func() {
		done <- fetch(srv)
	}()
outer:
	for {
		for {
			if retry {
				retry = false
				continue outer
			}
			select {
			case <-done:
				break outer
			default:
				retry = true
				continue
			}
		}
	}
	<-held
}

// Flagged: Go runs the deferred function only as the goroutine returns, after
// the send on out reaches done, so the result sits unread.
func TestReportedDeferredParameterClear(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		defer func() { out = nil }()
		out <- fetch(srv)
	}(done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the deferred function points out at a new channel before it
// sends, so nothing the goroutine sends reaches done.
func TestPassesDeferredReassignmentBeforeSend(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		defer func() {
			out = make(chan error, resultSlots)
			out <- fetch(srv)
		}()
	}(done)
	<-held
}

// Flagged: Go runs deferred calls in the reverse order they were deferred, so
// the later defer gives ch a new channel before the earlier one closes it, and
// the test waits on held with done unread.
func TestReportedDeferredReassignmentAfterDeferredClose(t *testing.T) {
	held := make(chan struct{})
	spare := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		defer func() { close(ch) }()
		defer func() { ch = spare }()
		done <- serve()
	}(held)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the inner function runs its deferred call as it returns, before
// the goroutine closes ch, so the close reaches spare and the test waits on
// held with done unread.
func TestReportedInvokedDeferredReassignmentBeforeClose(t *testing.T) {
	held := make(chan struct{})
	spare := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		func() { defer func() { ch = spare }() }()
		close(ch)
		done <- serve()
	}(held)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the goroutine closes held before the inner function gives ch a
// new channel.
func TestPassesCloseBeforeInvokedDeferredReassignment(t *testing.T) {
	held := make(chan struct{})
	spare := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		close(ch)
		func() { defer func() { ch = spare }() }()
		done <- serve()
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the inner function closes held before it returns and runs the
// deferred call that gives ch a new channel.
func TestPassesInvokedCloseBeforeItsDeferredReassignment(t *testing.T) {
	held := make(chan struct{})
	spare := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		func() {
			defer func() { ch = spare }()
			close(ch)
		}()
		done <- serve()
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the close was deferred last, so Go runs it first and closes
// held before the other deferred call gives ch a new channel.
func TestPassesDeferredCloseAfterDeferredReassignment(t *testing.T) {
	held := make(chan struct{})
	spare := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ch chan<- struct{}) {
		defer func() { ch = spare }()
		defer func() { close(ch) }()
		done <- serve()
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the default case leaves out alone, so on that path the send below
// the select reaches done and the result sits unread.
func TestReportedSendAfterSelectSiblingCaseReassignment(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
		}
		out <- serve()
	}(done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the default case returns, so only the path that cleared out
// reaches the send.
func TestPassesSendAfterSelectSiblingCaseReturns(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			return
		}
		out <- serve()
	}(done)
	<-held
}

// Flagged: the break leaves the select before the default case's return, so
// on that path the send below the select reaches done and the result sits
// unread.
func TestReportedSendAfterSelectBreakSkipsReturn(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			if retry {
				break
			}
			return
		}
		out <- serve()
	}(done)
	<-held // want `receive`
}

// Flagged: the break leaves the select ahead of the default case's write and
// return, so on that path the send below the select still reaches done.
func TestReportedSendAfterSelectBreakSkipsCaseWrite(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			if retry {
				break
			}
			out = nil
			return
		}
		out <- serve()
	}(done)
	<-held // want `receive`
}

// Not flagged: the default case clears out before its break, so no path
// reaches the send below the select with done.
func TestPassesSendAfterSelectWriteBeforeBreak(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			out = nil
			if retry {
				break
			}
			return
		}
		out <- serve()
	}(done)
	<-held
}

// Flagged: the labeled break names the select, so it skips the default case's
// return the same way.
func TestReportedSendAfterSelectLabeledBreakSkipsReturn(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func(out chan<- error) {
	pick:
		select {
		case <-stop:
			out = nil
		default:
			if retry {
				break pick
			}
			return
		}
		out <- serve()
	}(done)
	<-held // want `receive`
}

// Not flagged: the break ends the inner loop, so the default case still
// returns before the send.
func TestPassesSendAfterSelectInnerBreakBeforeReturn(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	retry := testing.Short()
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			for range resultSlots {
				if retry {
					break
				}
				ping()
			}
			return
		}
		out <- serve()
	}(done)
	<-held
}

// Not flagged: every case clears out, so the send below the select never
// reaches done.
func TestPassesSendAfterSelectEveryCaseReassignment(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			out = nil
		}
		out <- serve()
	}(done)
	<-held
}

// Flagged: Go runs the deferred assignment only as the goroutine returns, so
// the default case reaches the send below the select with out still holding
// done.
func TestReportedSendAfterSelectDeferredReassignment(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			defer func() { out = nil }()
		}
		out <- serve()
	}(done)
	<-held // want `receive`
}

// Not flagged: result holds the same channel as done, so the receive reads
// the worker's result.
func TestPassesReceiveThroughLocalCopy(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	result := done
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the captured worker reads done when it sends, and nothing
// assigns done between the copy and the receive, so result holds that channel.
func TestPassesReceiveThroughSavedCapturedChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	result := done
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the worker sends on result, which saved done before the launch,
// and nothing assigns done before the receive, so the receive reads the
// worker's result.
func TestPassesReceiveFromSourceOfSavedCapturedChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	result := done
	go func() {
		result <- fetch(srv)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the worker sends on result, which took done's channel at its
// assignment before the launch, and nothing assigns either one afterward, so
// the receive reads the worker's result.
func TestPassesReceiveFromSourceOfSplitSavedCapturedChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	var result chan error
	result = done
	go func() {
		result <- fetch(srv)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: result and saved each take the channel done holds, and nothing
// assigns done between the two, so the receive from saved reads the worker's
// result.
func TestPassesReceiveFromSaveSharedWithSplitSavedCapturedChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	var result chan error
	result = done
	go func() {
		result <- fetch(srv)
	}()
	saved := done
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the test points result at a new channel after the launch, so the
// captured worker can send there while the receive waits on done.
func TestReportedSplitSavedCapturedChannelReplacedAfterLaunch(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	var result chan error
	result = done
	go func() {
		result <- fetch(srv)
	}()
	result = make(chan error, resultSlots)
	if err := <-done; err != nil { // want `bare receive from done`
		t.Fatal(err)
	}
}

// Flagged: the worker saves done and sends on the save, and nothing changes
// done, so the send lands on done while the test waits on held.
func TestReportedWorkerSaveOfCapturedChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	go func() {
		out := done
		out <- fetch(srv)
	}()
	<-held // want `bare receive from held can block until the test times out if the goroutine that sends on done ends first`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the worker copies its save of done and sends on the copy, which
// holds the same channel, so the send lands on done while the test waits on held.
func TestReportedWorkerCopyOfSaveOfCapturedChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	go func() {
		out := done
		sink := out
		sink <- fetch(srv)
	}()
	<-held // want `bare receive from held can block until the test times out if the goroutine that sends on done ends first`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: Go evaluates done once before the range's first pass, so the
// loop reads the channel result saved even though the body then clears done.
// The test reads the worker's result before it waits on held.
func TestPassesRangeOverSourceOfSavedChannelClearedInBody(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	result := done
	go func() {
		result <- fetch(srv)
	}()
	for range done {
		done = nil
		break
	}
	<-held
}

// Not flagged: the worker sends on done, and the range's first receive from
// result, which saved done, runs before the body clears done, so the loop
// reads the worker's result before the test waits on held.
func TestPassesRangeOverSaveOfCapturedChannelClearedInBody(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	result := done
	go func() {
		done <- fetch(srv)
	}()
	for range result {
		done = nil
		break
	}
	<-held
}

// Flagged: done takes a new channel after the launch, so the worker sends on
// the channel result saved while the receive waits on the new one.
func TestReportedReceiveFromSourceReplacedAfterSave(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	result := done
	go func() {
		result <- fetch(srv)
	}()
	done = make(chan error, resultSlots)
	if err := <-done; err != nil { // want `bare receive from done`
		t.Fatal(err)
	}
}

// Flagged: done takes a new channel after the copy, so the captured worker
// can send there while the receive waits on result.
func TestReportedReceiveThroughSaveBeforeCapturedReplacement(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	result := done
	done = make(chan error, resultSlots)
	if err := <-result; err != nil { // want `bare receive from result can block until the test times out if the goroutine that sends on done ends first`
		t.Fatal(err)
	}
}

// Not flagged: done changes only after the receive, which returns once the
// worker's send has landed on the channel result holds.
func TestPassesReceiveThroughSaveBeforeLaterReplacement(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	result := done
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	done = nil
}

// Flagged: the loop replaces done after each receive, so the captured worker's
// second send can land on the new channel while the next pass waits on result.
func TestReportedReceiveThroughSaveBeforeReplacementInLoop(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	var done chan error
	done = make(chan error, resultSlots)
	go func() {
		for range 2 {
			done <- fetch(srv)
		}
	}()
	result := done
	for range 2 {
		if err := <-result; err != nil { // want `bare receive from result can block until the test times out if the goroutine that sends on done ends first`
			t.Fatal(err)
		}
		done = make(chan error, resultSlots)
	}
}

// Not flagged: the test reads the result through a copy of done before it
// waits on held, which fetch closes before it returns.
func TestPassesReceiveThroughTypedCopyBeforeWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	var result <-chan error = done
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Not flagged: converting done to a receive-only channel changes only its
// type, so the converted copy still holds the channel done holds.
func TestPassesReceiveThroughConvertedCopyBeforeWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	result := (<-chan error)(done)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Not flagged: a receive from done converted in place still reads the result
// before the test waits on held.
func TestPassesInlineConvertedReceiveBeforeWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	if err := <-(<-chan error)(done); err != nil {
		t.Fatal(err)
	}
	<-held
}

// Flagged: converting held in place still waits on held, so the test hangs
// with the error unread in done.
func TestReportedInlineConvertedWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-(<-chan struct{})(held) // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the goroutine sends its result on done converted in place, so the
// result sits unread while the test waits on held.
func TestReportedResultSentThroughConversion(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		(chan<- error)(done) <- fetch(srv)
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: a generic helper sends its result on done, so the result sits
// unread while the helper waits on held. The helper below converts done to C
// and must draw the same warning.
func reportedResultSentInGenericHelper[C ~chan error](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-held // want `^bare receive from held can block until the test times out if the goroutine that sends on done ends first; receive both in one select$`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: every type C's constraint admits is a channel, so C(done) holds the
// channel done holds and the result sits unread while the helper waits on held.
func reportedResultSentThroughTypeParamConversion[C ~chan error](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		C(done) <- fetch(srv)
	}()
	<-held // want `^bare receive from held can block until the test times out if the goroutine that sends on done ends first; receive both in one select$`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: C's type set is the intersection of its two unions, which leaves
// only chan error, so C(done) holds the channel done holds and the result sits
// unread while the helper waits on held.
func reportedResultSentThroughIntersectedConstraint[C interface {
	~chan error | ~int
	~chan error | ~string
}](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		C(done) <- fetch(srv)
	}()
	<-held // want `^bare receive from held can block until the test times out if the goroutine that sends on done ends first; receive both in one select$`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: every type C admits is a channel, so saved holds the channel the
// go statement passed, and the receive from saved reads the worker's result
// after done gets a new one.
func passesWaitOnGenericSavedResultChannel[C ~chan error](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(C, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	saved := done
	done = make(C)
	<-saved
	<-held
}

// Not flagged: every type C admits is a channel, so the range reads the
// worker's result before the helper waits on held.
func passesGenericResultRangedFirst[C ~chan error](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(C, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for err := range done {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	<-held
}

// Flagged: every type C admits is send-only, so a select on done would not
// compile, and the diagnostic asks for a channel the helper can receive the
// result from.
func reportedGenericSendOnlyResultChannel[C ~chan<- error](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(C, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-held // want `receive both in one select; Go rejects a receive from done, so keep a receive-capable channel for the result to select on`
}

// Flagged: C admits a send-only channel as well as a bidirectional one, and
// Go accepts a receive only when every channel C admits permits one, so a
// select on done would not compile and the diagnostic asks for a channel the
// helper can receive the result from.
func reportedGenericMixedDirectionResultChannel[C ~chan error | ~chan<- error](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(C, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	<-held // want `receive both in one select; Go rejects a receive from done, so keep a receive-capable channel for the result to select on$`
}

// Not flagged: this test only gives the generic helpers above a caller,
// since Go rejects a type parameter on a Test function.
func TestGenericHelpersRun(t *testing.T) {
	reportedResultSentInGenericHelper[chan error](t)
	reportedResultSentThroughTypeParamConversion[chan error](t)
	reportedResultSentThroughIntersectedConstraint[chan error](t)
	passesWaitOnGenericSavedResultChannel[chan error](t)
	passesGenericResultRangedFirst[chan error](t)
	reportedGenericSendOnlyResultChannel[chan<- error](t)
	reportedGenericMixedDirectionResultChannel[chan error](t)
}

// Flagged: the go statement passes done converted in place, so the result
// sent on the parameter sits unread while the test waits on held.
func TestReportedResultSentThroughConvertedArgument(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}((chan<- error)(done))
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: closing held converted in place still closes held, so the
// receive returns at once.
func TestPassesConvertedClose(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	close((chan<- struct{})(held))
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the range over done converted in place reads the result before
// the test waits on held.
func TestPassesResultRangedThroughConversion(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	for err := range (<-chan error)(done) {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	<-held
}

// Not flagged: a copy of a copy still holds the channel done holds.
func TestPassesReceiveThroughCopyOfCopy(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	first := done
	result := first
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

// Flagged: result takes a new channel before the wait, so the receive no
// longer reads done and the worker's result sits unread.
func TestReportedReceiveThroughReassignedCopy(t *testing.T) {
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	result := done
	result = spare
	if err := <-result; err != nil { // want `receive`
		t.Fatal(err)
	}
}

// Flagged: the write through p gives result a new channel before the wait,
// so the receive no longer reads done and the worker's result sits unread.
func TestReportedReceiveThroughCopyWrittenByPointer(t *testing.T) {
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	result := done
	p := &result
	*p = spare
	if err := <-result; err != nil { // want `receive`
		t.Fatal(err)
	}
}

// Flagged: when both selects take their default, nothing clears out, so the
// worker sends on done while the test waits on held.
func TestReportedSendAfterNestedSelectSkippingReassignment(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			select {
			case <-stop:
				out = nil
			default:
			}
		}
		out <- serve()
	}(done)
	<-held // want `receive`
}

// Not flagged: every case of both selects clears out, so the send below them
// never reaches done.
func TestPassesSendAfterNestedSelectEveryCaseReassignment(t *testing.T) {
	held := make(chan struct{})
	stop := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		select {
		case <-stop:
			out = nil
		default:
			select {
			case <-stop:
				out = nil
			default:
				out = nil
			}
		}
		out <- serve()
	}(done)
	<-held
}

// The snapshot and the worker both take the channel that done held at launch.
func TestPassesResultSavedBeforeLaunch(t *testing.T) {
	done := make(chan error, resultSlots)
	saved := done
	go func(out chan<- error) { out <- serve() }(done)
	done = make(chan error)
	<-saved
}

// The worker takes the replacement, so the earlier snapshot has no sender.
func TestReportedResultReplacedBetweenSaveAndLaunch(t *testing.T) {
	done := make(chan error, resultSlots)
	saved := done
	done = make(chan error, resultSlots)
	go func(out chan<- error) { out <- serve() }(done)
	<-saved // want `receive both in one select`
}

// The worker took the channel done held at launch, and the write through ptr
// replaces it before the snapshot, so a select on done or saved still waits on
// the replacement.
func TestReportedResultSavedAfterIndirectWrite(t *testing.T) {
	done := make(chan error, resultSlots)
	go func(out chan<- error) { out <- serve() }(done)
	ptr := &done
	*ptr = make(chan error)
	saved := done
	<-saved // want `save the channel done held at launch and select on it and saved`
}

// Not flagged: saved takes done before the write through ptr replaces it, so
// the receive reads the channel the worker sends on.
func TestPassesResultSavedBeforeIndirectWrite(t *testing.T) {
	done := make(chan error, resultSlots)
	go func(out chan<- error) { out <- serve() }(done)
	ptr := &done
	saved := done
	*ptr = make(chan error)
	<-saved
}

// Flagged: ptr goes to replaceChan, so the analyzer cannot place the write
// through it and cannot show that saved still holds the worker's channel.
func TestReportedResultSavedAfterPointerPassedOn(t *testing.T) {
	done := make(chan error, resultSlots)
	go func(out chan<- error) { out <- serve() }(done)
	ptr := &done
	replaceChan(ptr)
	saved := done
	<-saved // want `receive both in one select`
}

// The replacement has its own sender. Selecting it would read the wrong result.
func TestReportedWaitWithReadyReplacement(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) { out <- serve() }(done)
	done = make(chan error, resultSlots)
	done <- nil
	<-held // want `save the channel done held at launch and select on it and held`
}

// The inner break reaches return. Only the labeled break reaches the send,
// and that path clears out first.
func TestPassesInnerBreakReturnsBeforeSend(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
	outer:
		select {
		default:
			select {
			default:
				if testing.Short() {
					break
				}
				out = nil
				break outer
			}
			return
		}
		out <- serve()
	}(done)
	<-held
}

// Not flagged: result still holds done when the receive runs, and only the
// later write gives it another value.
func TestPassesReceiveThroughCopyWrittenAfterRead(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	result := done
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	result = nil
}

// Flagged: the second pass launches another worker on done while the receive
// waits on spare, which the first pass's write left in result.
func TestReportedReceiveThroughCopyWrittenLaterInLoop(t *testing.T) {
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	result := done
	for range 2 {
		go func() { done <- serve() }()
		if err := <-result; err != nil { // want `bare receive from result can block until the test times out if the goroutine that sends on done ends first`
			t.Fatal(err)
		}
		result = spare
	}
}

// A single pass cannot revisit the receive after result changes.
func TestPassesReceiveBeforeCopyWriteInSinglePass(t *testing.T) {
	done := make(chan error, resultSlots)
	result := done
	for range 1 {
		go func() { done <- serve() }()
		<-result
		result = nil
	}
}

// The initializer reads result before the assignment and runs only once.
func TestPassesReceiveBeforeCopyWriteInForInit(t *testing.T) {
	done := make(chan error, resultSlots)
	result := done
	go func() { done <- serve() }()
	var err error
	for result, err = nil, <-result; err != nil; {
		t.Fatal(err)
	}
}

// The jump reaches the same receive with result holding an empty channel.
func TestReportedReceiveAfterBackwardJump(t *testing.T) {
	done := make(chan error, resultSlots)
	result := done
wait:
	go func() { done <- serve() }()
	<-result // want `bare receive from result`
	result = make(chan error)
	goto wait
}

// Not flagged: the worker sends through result, which still holds done while
// the test waits on it, since the write to result comes after the receive.
func TestPassesCapturedCopyWrittenAfterWait(t *testing.T) {
	done := make(chan error, resultSlots)
	result := done
	go func() {
		result <- serve()
	}()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	result = nil
}

// Not flagged: result still holds done when the test receives from done, so
// the worker's send through result lands on the channel the test reads.
func TestPassesSourceReadWithCapturedCopyWrittenAfterWait(t *testing.T) {
	done := make(chan error, resultSlots)
	result := done
	go func() {
		result <- serve()
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	result = nil
}

// Flagged: the first pass gives result a new channel, so the second worker
// sends on it while the test waits on done.
func TestReportedSourceReadWithCapturedCopyRewrittenEachPass(t *testing.T) {
	done := make(chan error, resultSlots)
	result := done
	for range 2 {
		go func() { result <- serve() }()
		<-done // want `goroutine that sends on result ends first; receive both in one select`
		result = make(chan error, resultSlots)
	}
}

// Not flagged: the read through result takes the worker's result before the
// wait on held, and result holds done until the write after both.
func TestPassesCapturedCopyReadBeforeOtherWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	result := done
	go func() {
		result <- fetch(srv)
	}()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	<-held
	result = nil
}

// Not flagged: a pass that skips the read leaves its result for the next
// pass's receive through result, which holds done until the write after the
// loop.
func TestPassesCapturedCopySkippedReadInLoop(t *testing.T) {
	done := make(chan error, resultSlots)
	result := done
	for pass := range 2 {
		if pass == 0 {
			go func() { result <- serve() }()
			continue
		}
		<-result
	}
	result = nil
}

// Not flagged: the post statement reads each pass's result through result,
// which holds done until the write after the loop, before the next pass waits
// on ready.
func TestPassesCapturedCopyReadInPostBeforeNextWait(t *testing.T) {
	const passes = 2
	ready := make(chan struct{}, passes)
	ready <- struct{}{}
	ready <- struct{}{}
	done := make(chan error, resultSlots)
	result := done
	for pass := 0; pass < passes; pass, _ = pass+1, <-result {
		<-ready
		go func() { result <- serve() }()
	}
	result = nil
}

// Flagged: the worker took the channel done held at launch, and the write
// through ptr replaces it before the wait. Clearing ptr afterward does not
// undo that write.
func TestReportedWaitAfterWriteThroughClearedPointer(t *testing.T) {
	done := make(chan error, resultSlots)
	go func(out chan<- error) { out <- serve() }(done)
	ptr := &done
	*ptr = make(chan error)
	ptr = nil
	<-done // want `goroutine sends on the channel done held before it was replaced`
}

// Not flagged: ptr points at spare by the time of the write through it, so
// done still holds the channel the worker took.
func TestPassesWriteThroughRetargetedPointer(t *testing.T) {
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	go func(out chan<- error) { out <- serve() }(done)
	ptr := &done
	ptr = &spare
	*ptr = make(chan error)
	<-done
}

// The range keeps reading done after result changes. The worker sends on
// the replacement, so the next iteration can wait on held with that result unread.
func TestReportedRangeOverReassignedCapturedCopy(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots+1)
	done <- nil
	done <- nil
	result := done
	var launched bool
	for range result {
		if launched {
			<-held // want `receive both in one select`
			return
		}
		result = make(chan error, resultSlots)
		go func() { result <- fetch(srv) }()
		launched = true
	}
}

// Flagged: the range reads done, but result takes a new channel inside the
// body, so the worker sends on that one and the next pass waits on held.
func TestReportedRangeOverSourceOfReassignedCapturedCopy(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots+1)
	done <- nil
	done <- nil
	result := done
	var launched bool
	for range done {
		if launched {
			<-held // want `receive both in one select`
			return
		}
		result = make(chan error, resultSlots)
		go func() { result <- serve() }()
		launched = true
	}
}

// Each pass makes a new channel. The second pass waits on its own copy
// while the worker sends through the copy from the first pass.
func TestReportedCapturedCopyOfNewChannelEachPass(t *testing.T) {
	for pass := range 2 {
		done := make(chan error, resultSlots)
		result := done
		if pass == 0 {
			go func() { result <- serve() }()
			continue
		}
		<-result // want `goroutine sends on the channel result held before it was replaced`
		result = nil
	}
}

// The worker captures the first pass's replacement. The next pass copies
// done again, so its receive cannot read the worker's result.
func TestReportedCapturedReplacementFromPreviousPass(t *testing.T) {
	done := make(chan error, resultSlots)
	for pass := range 2 {
		result := done
		if pass > 0 {
			<-result // want `goroutine sends on the channel result held before it was replaced`
			return
		}
		result = make(chan error, resultSlots)
		go func() { result <- serve() }()
	}
}

// Flagged: the worker points its parameter at a new channel through p before
// closing it, so the close never reaches started and the wait hangs.
func TestReportedParameterReplacedThroughPointer(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		p := &ready
		*p = make(chan struct{})
		close(ready)
		done <- serve()
	}(started)
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: signal still holds started when the test waits on it, so the
// worker's close through signal reaches started. Clearing signal afterward
// comes too late to matter.
func TestPassesCopyClearedAfterWait(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	signal := started
	go func() {
		close(signal)
		done <- serve()
	}()
	<-started
	signal = nil
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: signal takes a new channel before the wait, so the worker can
// close that one and leave started open.
func TestReportedCopyReplacedBeforeWait(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	signal := started
	go func() {
		close(signal)
		done <- serve()
	}()
	signal = make(chan struct{})
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the worker closes started through c, a copy of its parameter,
// so the close reaches started before anything can return.
func TestPassesParameterCopyClosed(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		c := ready
		close(c)
		done <- serve()
	}(started)
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the worker sends its result through c, a copy of its parameter,
// so the result reaches done and sits unread while the test waits on held.
func TestReportedParameterCopySend(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		c := out
		c <- fetch(srv)
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: c took done from out before the worker clears out, so the result
// still reaches done and sits unread while the test waits on held.
func TestReportedParameterCopySendAfterParameterCleared(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		c := out
		out = nil
		c <- fetch(srv)
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: sink copies c, which took done from out before the worker clears
// out, so the send through sink still reaches done and the result sits unread
// while the test waits on held.
func TestReportedCopyOfParameterSaveSendAfterParameterCleared(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		c := out
		sink := c
		out = nil
		sink <- fetch(srv)
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the worker clears c only after sending through it, so the result
// still reaches done and sits unread while the test waits on held.
func TestReportedParameterCopyClearedAfterSend(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		c := out
		c <- fetch(srv)
		c = nil
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: Go runs the deferred close as the worker returns, after c takes a
// new channel, so the close never reaches started and the wait hangs.
func TestReportedParameterCopyReplacedBeforeDeferredClose(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		c := ready
		defer func() { close(c) }()
		c = make(chan struct{})
		done <- serve()
	}(started)
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: q copies p, so replacing the parameter through q points ready at a
// new channel and the close never reaches started.
func TestReportedParameterReplacedThroughPointerCopy(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		p := &ready
		q := p
		*q = make(chan struct{})
		close(ready)
		done <- serve()
	}(started)
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: r copies q, which copies p, so replacing the parameter through r
// points ready at a new channel and the close never reaches started.
func TestReportedParameterReplacedThroughPointerCopyOfCopy(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		p := &ready
		q := p
		r := q
		*r = make(chan struct{})
		close(ready)
		done <- serve()
	}(started)
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the worker points p at spare before writing through it, so
// ready still holds started when the worker closes it.
func TestPassesParameterPointerRetargeted(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		var spare chan<- struct{}
		p := &ready
		p, _ = pickChan(&spare)
		*p = make(chan struct{})
		close(ready)
		done <- serve()
	}(started)
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func pickChan(ch *chan<- struct{}) (*chan<- struct{}, bool) { return ch, true }

// Flagged: the first pass gives ready the spare channel, and the second pass
// closes spare instead of held, so the test waits on held with done unread.
func TestReportedParamWriteBelowCloseInLoop(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		spare := make(chan struct{})
		for pass := range 2 {
			if pass == 1 {
				close(ready)
				done <- serve()
				return
			}
			ready = spare
		}
	}(held)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: every pass sends on ready before pointing it at spare, so the
// first pass sends on held before ready changes and the receive from held
// returns.
func TestPassesParamWriteBelowSendInLoop(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		spare := make(chan struct{}, resultSlots)
		for range 2 {
			ready <- struct{}{}
			ready = spare
		}
		done <- serve()
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the range runs one pass, so the swap case's write never
// reaches a later pass of the select, and the default case closes held.
func TestPassesSelectCaseWriteInSinglePassRange(t *testing.T) {
	held := make(chan struct{})
	swap := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		spare := make(chan struct{})
		for range 1 {
			select {
			default:
				close(ready)
				done <- serve()
				return
			case <-swap:
				ready = spare
			}
		}
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: send and read both save done before done is cleared, so the
// worker's send on send is what the receive from read gets.
func TestPassesTwoSavesOfOneChannel(t *testing.T) {
	done := make(chan error, resultSlots)
	send, read := done, done
	done = nil
	go func() {
		send <- serve()
	}()
	if err := <-read; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: send and read save one channel before the loop, so the second
// pass reads from read what the first pass's worker sent on send.
func TestPassesTwoSavesOfOneChannelAcrossPasses(t *testing.T) {
	done := make(chan error, resultSlots)
	send, read := done, done
	done = nil
	for pass := range resultSlots + 1 {
		if pass > 0 {
			if err := <-read; err != nil {
				t.Fatal(err)
			}
			break
		}
		go func() {
			send <- serve()
		}()
	}
}

// Flagged: done changes between the two saves, so send holds the first channel
// and read the second, and the receive from read never gets the worker's send.
func TestReportedTwoSavesSplitByWrite(t *testing.T) {
	done := make(chan error, resultSlots)
	send := done
	done = make(chan error, resultSlots)
	read := done
	go func() {
		send <- serve()
	}()
	if err := <-read; err != nil { // want `receive both in one select`
		t.Fatal(err)
	}
}

// Flagged: the first pass can send an error on out while out still holds done
// and return, so held never closes and the test waits on it with done unread.
func TestReportedParamWriteBelowErrorSendInLoop(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		spare := make(chan error, resultSlots)
		for range 2 {
			if err := serve(); err != nil {
				out <- err
				return
			}
			out = spare
		}
		close(held)
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: signal saves started, and nothing writes started from the save
// through the wait, so the worker's close of signal releases the receive.
func TestPassesSaveOfChannelMadeAfterDeclaration(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	signal := started
	done := make(chan error, resultSlots)
	go func() {
		close(signal)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: signal takes started at its init assignment, and nothing
// writes either one through the wait, so the worker's close releases it.
func TestPassesInitSaveOfChannelMadeAfterDeclaration(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	var signal chan struct{}
	signal = started
	done := make(chan error, resultSlots)
	go func() {
		close(signal)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: started gets a new channel after signal takes it, so the worker's
// close of signal never reaches the channel the test waits on.
func TestReportedInitSaveOfChannelReplacedBeforeWait(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	var signal chan struct{}
	signal = started
	started = make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		close(signal)
		done <- serve()
	}()
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the worker closes signal and the test waits on signal itself,
// so the receive proceeds once the worker starts, whatever started holds.
func TestPassesReceiveOnSaveTheWorkerCloses(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	signal := started
	done := make(chan error, resultSlots)
	go func() {
		close(signal)
		done <- serve()
	}()
	<-signal
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: started gets a new channel after signal saves it, so the worker's
// close of signal never reaches the channel the test waits on.
func TestReportedSaveOfChannelReplacedBeforeWait(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	signal := started
	started = make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		close(signal)
		done <- serve()
	}()
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the first pass closes ready before clearing it in the same
// block, so the close reaches held.
func TestPassesParamClearedBelowCloseInNestedBlock(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		for range 3 {
			if ready != nil {
				close(ready)
				ready = nil
			}
			_ = serve()
		}
		done <- serve()
	}(held)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the first pass sends on out while out still holds done, then
// clears it, and the worker can return before closing held, so the test
// waits on held with that result unread.
func TestReportedParamClearedBelowSendInNestedBlock(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		for range 3 {
			if out != nil {
				out <- serve()
				out = nil
			}
		}
		if err := serve(); err != nil {
			return
		}
		close(held)
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: each pass makes held again before signal saves it, so the worker
// an earlier pass started closes the old channel and a later pass waits on
// the new one with done unread.
func TestReportedNextPassRemakesSavedHeld(t *testing.T) {
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	var held chan struct{}
	for range resultSlots + 1 {
		held = make(chan struct{})
		signal := held
		select {
		default:
			<-signal // want `receive`
		case <-start:
			go func() {
				close(signal)
				done <- serve()
			}()
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: each pass makes held again through ptr before signal saves it, so
// a later pass waits on a new channel the earlier worker never closes.
func TestReportedNextPassRemakesSavedHeldThroughPointer(t *testing.T) {
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	var held chan struct{}
	ptr := &held
	for range resultSlots + 1 {
		*ptr = make(chan struct{})
		signal := held
		select {
		default:
			<-signal // want `receive`
		case <-start:
			go func() {
				close(signal)
				done <- serve()
			}()
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: each pass makes held again before signal's init assignment takes
// it, so the body's fill on an earlier pass reaches the old channel and a later
// pass waits on the new one with done unread.
func TestReportedNextPassRemakesInitSavedHeld(t *testing.T) {
	start := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	start <- struct{}{}
	var held chan struct{}
	for range resultSlots + 1 {
		held = make(chan struct{}, resultSlots)
		var signal chan struct{}
		signal = held
		select {
		default:
			<-signal // want `receive`
		case <-start:
			go func() { done <- serve() }()
			held <- struct{}{}
			continue
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: signal saves started and started keeps that channel through
// the wait, so the worker's close of started releases the receive on signal.
func TestPassesReceiveOnSaveTheWorkerClosesSource(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	signal := started
	done := make(chan error, resultSlots)
	go func() {
		close(started)
		done <- serve()
	}()
	<-signal
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the body fills buffered started before the wait, and signal
// saved that same channel.
func TestPassesReceiveOnSaveTheBodyFills(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{}, resultSlots)
	signal := started
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	started <- struct{}{}
	<-signal
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: signal took started's channel at its init assignment and
// nothing writes signal again, so the body's fill of started reaches the
// channel the test waits on through signal.
func TestPassesReceiveOnInitSaveTheBodyFills(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{}, resultSlots)
	var signal chan struct{}
	signal = started
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	started <- struct{}{}
	<-signal
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: signal gets a new channel after its init assignment, so the body's
// fill of started no longer reaches the channel the test waits on.
func TestReportedReceiveOnInitSaveReplacedBeforeWait(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{}, resultSlots)
	var signal chan struct{}
	signal = started
	signal = make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	started <- struct{}{}
	<-signal // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the body fills buffered signal, and started still holds the
// channel signal saved when the test waits on started.
func TestPassesReceiveOnSourceTheBodyFillsThroughSave(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{}, resultSlots)
	signal := started
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	signal <- struct{}{}
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the body fills started while it still holds the channel signal
// saved, so clearing started afterward leaves the receive on signal released.
func TestPassesReceiveOnSaveAfterSourceClearedPastFill(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{}, resultSlots)
	signal := started
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	started <- struct{}{}
	started = nil
	<-signal
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the body fills the channel signal saved, then started gets a new
// channel that nothing fills before the test waits on it.
func TestReportedReceiveOnSourceRemadeAfterFillThroughSave(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{}, resultSlots)
	signal := started
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	signal <- struct{}{}
	started = make(chan struct{}, resultSlots)
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: started gets a new channel after signal saves it, so the body's
// fill of started never reaches the channel the test waits on.
func TestReportedReceiveOnSaveSourceRemadeBeforeFill(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{}, resultSlots)
	signal := started
	started = make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	started <- struct{}{}
	<-signal // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: started gets a new channel after signal saves it, so the worker's
// close of started never reaches the channel the test waits on.
func TestReportedWorkerClosesSourceReplacedAfterSave(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	signal := started
	started = make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		close(started)
		done <- serve()
	}()
	<-signal // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the body fills started and then gives it a new channel before
// signal saves it, so signal waits on the new, empty channel.
func TestReportedBodyFillsSourceReplacedBeforeSave(t *testing.T) {
	started := make(chan struct{}, resultSlots)
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	started <- struct{}{}
	started = make(chan struct{}, resultSlots)
	signal := started
	<-signal // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the case variable held is local to the test like any other, and
// the worker can end before anything fires the channel it holds.
func TestReportedTypeSwitchCaseVariable(t *testing.T) {
	var event any = make(chan struct{})
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	switch held := event.(type) {
	case chan struct{}:
		<-held // want `receive both in one select`
	case chan error:
		<-held // want `receive both in one select`
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a goroutine started in the case closes the case variable the
// test waits on.
func TestPassesTypeSwitchCaseVariableClosedByWorker(t *testing.T) {
	var event any = make(chan struct{})
	done := make(chan error, resultSlots)
	switch held := event.(type) {
	case chan struct{}:
		go func() {
			close(held)
			done <- serve()
		}()
		<-held
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the go statement passes started as ready while started still
// holds the channel signal saved, so the worker's close of ready reaches signal
// even though started changes before the wait.
func TestPassesReceiveOnSaveTheWorkerClosesPassedSource(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	signal := started
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		close(ready)
		done <- serve()
	}(started)
	started = nil
	<-signal
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: started gets a new channel after signal saves it and before the go
// statement passes it, so the worker closes a channel signal never held.
func TestReportedWorkerClosesPassedSourceReplacedAfterSave(t *testing.T) {
	var started chan struct{}
	started = make(chan struct{})
	signal := started
	started = make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		close(ready)
		done <- serve()
	}(started)
	<-signal // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: send and read save ch while it holds one channel, so the body's
// send on buffered send fills the channel the test waits on through read.
func TestPassesReceiveOnSaveTheBodyFillsThroughSiblingSave(t *testing.T) {
	var ch chan struct{}
	ch = make(chan struct{}, resultSlots)
	send, read := ch, ch
	ch = nil
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	send <- struct{}{}
	<-read
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the worker closes send, which saved the same channel as read.
func TestPassesReceiveOnSaveTheWorkerClosesSiblingSave(t *testing.T) {
	var ch chan struct{}
	ch = make(chan struct{})
	send, read := ch, ch
	ch = nil
	done := make(chan error, resultSlots)
	go func() {
		close(send)
		done <- serve()
	}()
	<-read
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: ch gets a new channel between the two saves, so the body fills the
// channel send holds while read holds the other one.
func TestReportedBodyFillsSiblingSaveOfReplacedSource(t *testing.T) {
	var ch chan struct{}
	ch = make(chan struct{}, resultSlots)
	send := ch
	ch = make(chan struct{}, resultSlots)
	read := ch
	done := make(chan error, resultSlots)
	go func() { done <- serve() }()
	send <- struct{}{}
	<-read // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: c is declared without a value and then takes done from out, so the
// send through c reaches done and sits unread while the test waits on held.
func TestReportedParameterSplitCopySend(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		var c chan<- error
		c = out
		c <- fetch(srv)
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: c takes started from ready after its declaration, so the close
// through c reaches started before anything can return.
func TestPassesParameterSplitCopyClosed(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		var c chan<- struct{}
		c = ready
		close(c)
		done <- serve()
	}(started)
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: c takes started from ready and then a new channel, so the close
// never reaches started and the wait hangs.
func TestReportedParameterSplitCopyReplacedBeforeClose(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(ready chan<- struct{}) {
		var c chan<- struct{}
		c = ready
		c = make(chan struct{})
		close(c)
		done <- serve()
	}(started)
	<-started // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the goto can skip the assignment that gives c the channel out
// holds, leaving c nil, so the analyzer cannot show the send reaches done.
func TestPassesParameterSplitCopySkippedByGoto(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		var c chan<- error
		if srv == nil {
			goto send
		}
		c = out
	send:
		c <- fetch(srv)
	}(done)
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: c took done from out before the worker clears out, so the send
// through c still reaches done and sits unread while the test waits on held.
func TestReportedParameterSplitCopySendAfterParameterCleared(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		var c chan<- error
		c = out
		out = nil
		c <- fetch(srv)
	}(done)
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the worker points c at sink, a channel the test made, so the
// result sits unread on sink while the test waits on held.
func TestReportedParameterSplitCopyReplacedWithTestChannel(t *testing.T) {
	held := make(chan struct{})
	sink := make(chan error, resultSlots)
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		var c chan<- error
		c = out
		out = nil
		c = sink
		c <- serve()
	}(done)
	<-held // want `goroutine that sends on sink ends first`
}

// Not flagged: sink is the worker's own channel, so no channel of the test
// holds the result.
func TestPassesParameterSplitCopyReplacedWithWorkerChannel(t *testing.T) {
	held := make(chan struct{})
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		sink := make(chan error, resultSlots)
		var c chan<- error
		c = out
		out = nil
		c = sink
		c <- serve()
	}(done)
	<-held
}

// Flagged: Go runs the deferred send as the worker returns, after c takes the
// channel done holds, so the result sits unread on done while the test waits
// on held.
func TestReportedDeferredSendAfterCapturedAssign(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		var c chan error
		var err error
		defer func() { c <- err }()
		c = done
		err = fetch(srv)
	}()
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the return can run the deferred send before the assignment
// gives c the channel done holds, leaving c nil, so the analyzer cannot show
// the send reaches done.
func TestPassesDeferredSendReturnBeforeCapturedAssign(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		var c chan error
		var err error
		defer func() { c <- err }()
		if srv == nil {
			return
		}
		c = done
		err = fetch(srv)
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: Go evaluates <-c before the assignment gives c the channel done
// holds, so the receive waits on a nil channel while the result sits unread.
func TestReportedSplitCopyReceiveBeforeInit(t *testing.T) {
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	var c chan error
	c, _ = done, <-c // want `receive both in one select`
	if err := <-c; err != nil {
		t.Fatal(err)
	}
}

// Flagged: *p denotes held, so the receive through p waits on held while the
// worker's result sits unread on done.
func TestReportedWaitThroughPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) { out <- fetch(srv) }(done)
	p := &held
	<-(*p) // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: *q denotes done, so the receive through q reads the worker's
// result before the test waits on held.
func TestPassesResultReadThroughPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) { out <- fetch(srv) }(done)
	q := &done
	if err := <-*q; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Not flagged: *p denotes done when the range evaluates it, so the loop reads
// the result before the test waits on held.
func TestPassesResultRangedThroughPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	p := &done
	go func() {
		done <- fetch(srv)
	}()
	for err := range *p {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
	<-held
}

// Not flagged: *p denotes tmp, so the send through p fills the buffered
// channel the receive through p reads one line later.
func TestPassesBodyFillsBufferedChannelThroughPointer(t *testing.T) {
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	tmp := make(chan bool, resultSlots)
	p := &tmp
	*p <- true
	<-*p
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: saved takes the channel the go statement passed before done
// gets a new one, so the receive from saved reads the worker's result.
func TestPassesWaitOnSplitSavedResultChannel(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	var saved chan error
	saved = done
	done = make(chan error)
	<-saved
	<-held
}

// Flagged: saved took the channel the go statement passed, but the test
// points saved at a new channel before it waits, so the result sits unread.
func TestReportedSplitSaveReplacedBeforeWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(out chan<- error) {
		out <- fetch(srv)
	}(done)
	var saved chan error
	saved = done
	done = make(chan error)
	saved = make(chan error)
	<-saved // want `because done can hold a different channel by the time of the receive; save the channel done held at launch and select on it and saved`
	<-held  // want `because done can hold a different channel by the time of the receive; save the channel done held at launch and select on it and held`
}

// Flagged: *p denotes done, so the worker's result sits unread on done while
// the test waits on held.
func TestReportedWorkerSendsThroughPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	p := &done
	go func() {
		*p <- fetch(srv)
	}()
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: p takes done's address in an assignment after its declaration, and
// nothing writes p after the go statement, so *p denotes done when the worker
// sends and the result sits unread while the test waits on held.
func TestReportedWorkerSendsThroughAssignedPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	var p *chan error
	p = &done
	go func() {
		*p <- fetch(srv)
	}()
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: nothing writes through p, so taking spare's address leaves
// spare alone, and saved holds the channel the go statement passed through p
// when the test reads the result from saved before waiting on held.
func TestPassesResultReadThroughCopyOfRepointedTarget(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	p := &done
	p = &spare
	go func(out chan<- error) {
		out <- fetch(srv)
	}(*p)
	saved := spare
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	<-held
}

// Flagged: the write through p gives spare a new channel before saved copies
// it, so saved holds that new channel and the result sits unread on the one
// the go statement passed.
func TestReportedCopyTakenAfterWriteThroughRepointedPointer(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	p := &done
	p = &spare
	go func(out chan<- error) {
		out <- fetch(srv)
	}(*p)
	*p = make(chan error, resultSlots)
	saved := spare
	if err := <-saved; err != nil { // want `receive`
		t.Fatal(err)
	}
	<-held // want `receive`
}

// Not flagged: p takes started's address in an assignment after its
// declaration, and nothing writes p after the go statement, so the
// goroutine's close through p fires started before anything can return.
func TestPassesStartedClosedThroughAssignedPointer(t *testing.T) {
	started := make(chan struct{})
	var p *chan struct{}
	p = &started
	done := make(chan error, resultSlots)
	go func() {
		close(*p)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the test points p at spare after the go statement, so the
// goroutine's close through p can land on spare and leave started open.
func TestReportedStartedClosedThroughPointerRepointedAfterLaunch(t *testing.T) {
	started := make(chan struct{})
	spare := make(chan struct{})
	var p *chan struct{}
	p = &started
	done := make(chan error, resultSlots)
	go func() {
		close(*p)
		done <- serve()
	}()
	p = &spare
	<-started // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: each pass points p at started before the go statement and
// writes p again only on the next pass, after the wait, so while the test
// waits on started the goroutine's close through p can land nowhere else.
func TestPassesStartedClosedThroughPointerRepointedAheadEachPass(t *testing.T) {
	spare := make(chan struct{})
	var p *chan struct{}
	for range 2 {
		started := make(chan struct{})
		p = &spare
		p = &started
		done := make(chan error, resultSlots)
		go func() {
			close(*p)
			done <- serve()
		}()
		<-started
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// Flagged: the test clears p only after it reads done, so nothing writes p
// between the go statement and the wait on held, and the result sits unread
// on done while the test waits.
func TestReportedWorkerSendsThroughAssignedPointerClearedAfterWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	var p *chan error
	p = &done
	go func() {
		*p <- fetch(srv)
	}()
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	p = nil
}

// Flagged: p holds done's address from its declaration, and the test clears p
// only after it reads done, so nothing writes p between the go statement and
// the wait on held, and the result sits unread on done while the test waits.
func TestReportedWorkerSendsThroughDeclaredPointerClearedAfterWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	p := &done
	go func() {
		*p <- fetch(srv)
	}()
	<-held // want `receive both in one select`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	p = nil
}

// Not flagged, though this wait can hang: if fetch ends before it reaches
// held, nothing closes held. p holds done's address from its declaration, but
// the test points p at spare between the go statement and the wait, so the
// result may sit on done or on spare, and advice naming done could send the
// reader to the wrong channel.
func TestPassesWorkerSendsThroughDeclaredPointerRepointedBeforeWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	p := &done
	go func() {
		*p <- fetch(srv)
	}()
	p = &spare
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the second pass waits on started ahead of its own go statement,
// so only the first pass's goroutine can close it, and that goroutine can run
// while the second pass points p at spare and close spare instead.
func TestReportedStartedClosedThroughPointerRepointedBeforeNextPassWait(t *testing.T) {
	started := make(chan struct{})
	spare := make(chan struct{})
	done := make(chan error, 2*resultSlots)
	var p *chan struct{}
	for i := range 2 {
		p = &spare
		p = &started
		if i == 1 {
			<-started // want `receive`
		}
		go func() {
			close(*p)
			done <- serve()
		}()
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the block's done is the channel the test waits on and hides the
// outer done the goroutine sends on, so a select naming done in both cases
// would read the block's channel twice. The diagnostic asks for the outer
// done under a new name.
func TestReportedWaitOnNameHidingResult(t *testing.T) {
	done := make(chan error, resultSlots)
	go func() {
		done <- serve()
	}()
	{
		done := make(chan struct{})
		srv := newFakeServer(func() { close(done) })
		go func() {
			if err := fetch(srv); err != nil {
				t.Error(err)
			}
		}()
		<-done // want `goroutine that sends on an outer done ends first; another declaration hides that done here, so save it under a new name before that declaration and select on the new name and done`
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: done goes out of scope with the block that starts the worker, so
// the wait on held after the block cannot name done in a select. The
// diagnostic asks for a variable this receive can see to hold done's channel.
func TestReportedWaitAfterResultScopeEnds(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	{
		done := make(chan error, resultSlots)
		go func() {
			done <- fetch(srv)
		}()
	}
	<-held // want `goroutine that sends on done ends first; done is out of scope here, so keep its channel in a variable this receive can see and select on that variable and held`
}

// Flagged: the outer done is declared before the block, so it is the done in
// scope at the wait, while the worker sends on the block's done. The
// diagnostic says the block's done is out of scope, since saving it before
// the outer declaration would come before that channel exists.
func TestReportedWaitAfterResultScopeEndsUnderOuterName(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	defer close(done)
	{
		done := make(chan error, resultSlots)
		go func() {
			done <- fetch(srv)
		}()
	}
	<-held // want `goroutine that sends on done ends first; done is out of scope here, so keep its channel in a variable this receive can see and select on that variable and held`
}

// Flagged: ready copies held, and the block around the wait declares another
// held. The diagnostic names ready, the channel this receive reads, since a
// select naming held there would read the block's channel instead.
func TestReportedWaitThroughCopyWhereSourceIsHidden(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	ready := held
	done := make(chan error, resultSlots)
	go func() {
		done <- fetch(srv)
	}()
	{
		held := make(chan struct{})
		defer close(held)
		<-ready // want `bare receive from ready can block until the test times out if the goroutine that sends on done ends first; receive both in one select`
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged, though this wait can hang: if fetch ends before it reaches
// held, nothing closes held. The test points p at spare between the go
// statement and the wait, so the result may sit on done or on spare, and
// advice naming done could send the reader to the wrong channel.
func TestPassesWorkerSendsThroughPointerRepointedBeforeWait(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	spare := make(chan error, resultSlots)
	var p *chan error
	p = &done
	go func() {
		*p <- fetch(srv)
	}()
	p = &spare
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged, though this wait can hang: if fetch ends before it reaches
// held, nothing closes held. The second pass points p at spare before its
// wait, so the first pass's result may sit on done or on spare, and advice
// naming done could send the reader to the wrong channel.
func TestPassesWorkerSendsThroughPointerRepointedOnNextPass(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, 2*resultSlots)
	spare := make(chan error, resultSlots)
	var p *chan error
	for i := range 2 {
		p = &spare
		p = &done
		if i == 1 {
			<-held
		}
		go func() {
			*p <- fetch(srv)
		}()
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: Go assigns each argument to its parameter when the call runs, so
// the literal called with started closes started before anything can return.
func TestPassesStartedClosedThroughCalledLiteral(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan<- struct{}) { close(ch) }(started)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the called literal's out holds done, so the worker's send lands on
// done, and fetch can fail before the server closes held.
func TestReportedWorkerSendsThroughCalledLiteral(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		func(out chan<- error) { out <- fetch(srv) }(done)
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: c copies ch, which holds started, so the called literal closes
// started before anything can return.
func TestPassesStartedClosedThroughCopyInCalledLiteral(t *testing.T) {
	started := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan<- struct{}) {
			c := ch
			close(c)
		}(started)
		done <- serve()
	}()
	<-started
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: replaceChan points ch at a new channel through its address, so the
// close reaches that channel and never held.
func TestReportedHeldClosedAfterCalledLiteralParamAddressTaken(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			replaceChan(&ch)
			close(ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: Go evaluates the argument p before the called literal's body runs,
// so out holds done at the send even though the body sets p to nil first.
func TestReportedWorkerSendsThroughCalledLiteralAfterArgCleared(t *testing.T) {
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func(p chan<- error) {
		func(out chan<- error) {
			p = nil
			out <- fetch(srv)
		}(p)
	}(done)
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the called literal closes held before replaceChan takes ch's
// address, so the close reaches held whatever replaceChan does after it.
func TestPassesHeldClosedBeforeCalledLiteralParamAddressTaken(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			close(ch)
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: Go hands &ch to the inner literal before its body runs, so
// replaceChan points ch at a new channel ahead of the close even though &ch
// is written after the body.
func TestReportedHeldClosedAfterParamAddressPassedToCalledLiteral(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			func(p *chan error) {
				replaceChan(p)
				close(ch)
			}(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the deferred literal runs replaceChan only as its function
// returns, after the close reaches held.
func TestPassesHeldClosedBeforeDeferredLiteralTakesParamAddress(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			defer func(p *chan error) {
				replaceChan(p)
			}(&ch)
			close(ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the child closes ch only after ready closes, and replaceChan points
// ch at a new channel before that, so the close never reaches held.
func TestReportedHeldClosedInChildAfterParentTakesParamAddress(t *testing.T) {
	held := make(chan error)
	ready := make(chan struct{})
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			go func() {
				<-ready
				close(ch)
			}()
			replaceChan(&ch)
			close(ready)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the child closes ch before it takes ch's address itself, and
// nothing outside the child takes it, so the close reaches held.
func TestPassesHeldClosedInChildBeforeItTakesParamAddress(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			go func() {
				close(ch)
				replaceChan(&ch)
			}()
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: Go evaluates the first argument, which closes held, before the
// called literal's body runs replaceChan through p.
func TestPassesHeldClosedInArgBeforeCalledLiteralTakesParamAddress(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			func(_ int, p *chan error) {
				replaceChan(p)
			}(func() int {
				close(ch)

				return 0
			}(), &ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the parent waits on finished, which the child closes only after
// it closes ch, so replaceChan runs after the close reaches held.
func TestPassesHeldClosedInChildBeforeParentWaitsToTakeParamAddress(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				close(ch)
				close(finished)
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the child closes finished before ch, so the parent's wait can end
// and replaceChan can point ch at a new channel ahead of the close.
func TestReportedHeldClosedInChildAfterItEndsParentWait(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				close(finished)
				close(ch)
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the child closes ch only through closeIt, which it calls after
// closing finished, so the parent's wait can end and replaceChan can point ch
// at a new channel ahead of the close.
func TestReportedHeldClosedInStoredLiteralAfterChildEndsParentWait(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				closeIt := func() { close(ch) }
				close(finished)
				closeIt()
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the argument only passes the literal that closes ch, and the called
// body runs replaceChan before it calls that literal.
func TestReportedHeldClosedInPassedLiteralAfterCalledLiteralTakesParamAddress(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			func(closeIt func(), p *chan error) {
				replaceChan(p)
				closeIt()
			}(func() { close(ch) }, &ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: finished copies a channel that already holds a value, so the
// parent's wait can end before the child closes ch, and replaceChan can point
// ch at a new channel ahead of the close.
func TestReportedHeldClosedInChildAfterParentWaitsOnFilledCopy(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			filled := make(chan struct{}, resultSlots)
			filled <- struct{}{}
			finished := filled
			go func() {
				close(ch)
				finished <- struct{}{}
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the child closes ch before it returns and runs its deferred
// close of finished, so replaceChan runs after the close reaches held.
func TestPassesHeldClosedInChildBeforeDeferredCloseEndsParentWait(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				close(ch)
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the child defers the literal that closes ch after it defers
// the close of finished, so Go runs that literal first.
func TestPassesHeldClosedInLaterDeferredLiteralBeforeParentWaitEnds(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				defer func() { close(ch) }()
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the child defers the close of finished inside a block of its
// own, which ends no call, so the literal that closes ch is still deferred
// later in the same call and Go runs it first.
func TestPassesHeldClosedInLaterDeferredLiteralAfterBlockWithClose(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				{
					defer close(finished)
				}
				defer func() { close(ch) }()
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: a label on the block holding the close of finished adds no
// branch the goto above it does not already take, so the literal that closes
// ch is still deferred later in the same call and Go runs it first.
func TestPassesHeldClosedInLaterDeferredLiteralAfterLabeledBlockWithClose(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				goto register
			register:
				{
					defer close(finished)
				}
				defer func() { close(ch) }()
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the child defers the literal that closes ch before it defers the
// close of finished, so Go closes finished first and replaceChan can point ch
// at a new channel ahead of the close.
func TestReportedHeldClosedInEarlierDeferredLiteralAfterParentWaitEnds(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				defer func() { close(ch) }()
				defer close(finished)
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the goto skips the parent's wait on finished, so replaceChan can
// point ch at a new channel before the child closes it.
func TestReportedHeldClosedInChildAfterGotoSkipsParentWait(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				close(ch)
				close(finished)
			}()
			if handshake() != nil {
				goto redirect
			}
			<-finished
		redirect:
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the goto jumps past replaceChan as well as the wait, so every
// path that reaches replaceChan waits on finished first.
func TestPassesHeldClosedInChildWhenGotoSkipsParamAddress(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				close(ch)
				close(finished)
			}()
			if handshake() != nil {
				goto end
			}
			<-finished
			replaceChan(&ch)
		end:
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the later deferred literal only starts a goroutine and returns, so
// Go can close finished while that goroutine still waits on replaced, and its
// close then reaches the channel replaceChan put in ch.
func TestReportedHeldClosedInGoroutineStartedByLaterDeferredLiteral(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			replaced := make(chan struct{})
			go func() {
				defer close(finished)
				defer func() {
					go func() {
						<-replaced
						close(ch)
					}()
				}()
			}()
			<-finished
			replaceChan(&ch)
			close(replaced)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the deferred literal starts the goroutine that closes ch and then
// closes finished itself, so the parent's wait can end while that goroutine
// still waits on replaced.
func TestReportedHeldClosedInGoroutineStartedAheadOfDeferredFire(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			replaced := make(chan struct{})
			go func() {
				defer func() {
					go func() {
						<-replaced
						close(ch)
					}()
					close(finished)
				}()
			}()
			<-finished
			replaceChan(&ch)
			close(replaced)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the first pass defers the literal that closes ch and the second
// defers the close of finished, so Go closes finished first and replaceChan
// can point ch at a new channel ahead of the close.
func TestReportedHeldClosedInLiteralDeferredOnEarlierPass(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				for pass := range 2 {
					if pass == 1 {
						defer close(finished)
						continue
					}
					defer func() { close(ch) }()
				}
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: the goto runs the child's statements again, so the first run
// defers the literal that closes ch and the second defers the close of
// finished, and Go closes finished first.
func TestReportedHeldClosedInLiteralDeferredBeforeGotoRepeats(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				var pass int
			again:
				if pass == 1 {
					defer close(finished)
				}
				if pass == 0 {
					defer func() { close(ch) }()
					pass++
					goto again
				}
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the loop holds only the literal that closes ch, so every defer
// of it follows the close of finished, and Go runs it first.
func TestPassesHeldClosedInLiteralDeferredInLoopAfterDeferredClose(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				for pass := range 2 {
					if pass == 1 {
						defer func() { close(ch) }()
					}
				}
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the loop holds both defers, but they sit in a literal called
// on one pass, and Go runs that literal's deferred calls when it returns, so
// the literal that closes ch still runs ahead of the close of finished.
func TestPassesHeldClosedInLiteralDeferredInCalledLiteralInLoop(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				for pass := range 2 {
					if pass == 1 {
						func() {
							defer close(finished)
							defer func() { close(ch) }()
						}()
					}
				}
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: the goto jumps back over both defers, but they sit in a
// literal called on one run, so the literal that closes ch still runs ahead
// of the close of finished.
func TestPassesHeldClosedInLiteralDeferredInCalledLiteralBeforeGoto(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			go func() {
				var pass int
			again:
				if pass == 1 {
					func() {
						defer close(finished)
						defer func() { close(ch) }()
					}()
				}
				if pass == 0 {
					pass++
					goto again
				}
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Not flagged: converting the new channel to finishSignal changes only its
// type, so the parent still waits for the child to close ch first.
func TestPassesHeldClosedInChildBeforeParentWaitsOnConvertedChannel(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := finishSignal(make(chan struct{}))
			go func() {
				close(ch)
				close(finished)
			}()
			<-finished
			replaceChan(&ch)
		}(held)
		done <- serve()
	}()
	<-held
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// finishSignal is a channel type of its own, so a fixture can convert a new
// channel to it.
type finishSignal chan struct{}

// Flagged: the close of finished and the literal that closes ch sit in
// separate branches, so the first call closes finished and only the second
// call defers the literal, after replaceChan points ch at a new channel.
func TestReportedHeldClosedInLiteralDeferredOnBranchOfLaterCall(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			replaced := make(chan struct{})
			go func() {
				for pass := range 2 {
					func() {
						if pass == 0 {
							defer close(finished)
						}
						if pass == 1 {
							<-replaced
							defer func() { close(ch) }()
						}
					}()
				}
			}()
			<-finished
			replaceChan(&ch)
			close(replaced)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: on the second call the goto skips the close of finished, so that
// call defers only the literal that closes ch, after replaceChan points ch at
// a new channel.
func TestReportedHeldClosedInLiteralDeferredAfterGotoSkipsClose(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			replaced := make(chan struct{})
			go func() {
				for pass := range 2 {
					func() {
						if pass == 1 {
							<-replaced
							goto skip
						}
						defer close(finished)
					skip:
						if pass == 1 {
							defer func() { close(ch) }()
						}
					}()
				}
			}()
			<-finished
			replaceChan(&ch)
			close(replaced)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Flagged: on the second call the first goto jumps past both defers and the
// second jumps back between them, so that call defers only the literal that
// closes ch, after replaceChan points ch at a new channel.
func TestReportedHeldClosedInLiteralDeferredAfterGotoDetourSkipsClose(t *testing.T) {
	held := make(chan error)
	done := make(chan error, resultSlots)
	go func() {
		func(ch chan error) {
			finished := make(chan struct{})
			replaced := make(chan struct{})
			go func() {
				for pass := range 2 {
					func() {
						if pass == 1 {
							<-replaced
							goto detour
						}
						defer close(finished)
					skip:
						if pass == 1 {
							defer func() { close(ch) }()
						}
						return
					detour:
						goto skip
					}()
				}
			}()
			<-finished
			replaceChan(&ch)
			close(replaced)
		}(held)
		done <- serve()
	}()
	<-held // want `receive`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
