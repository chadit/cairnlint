package redundanterrnilcheck

import (
	"errors"
	"testing"
)

// TestRedundantIs flags a nil check made redundant by a following errors.Is.
func TestRedundantIs(t *testing.T) {
	err := doThing()
	if err == nil { // want `redundant err == nil check`
		t.Fatal("expected error")
	}

	if !errors.Is(err, ErrSentinel) {
		t.Errorf("want sentinel: %v", err)
	}
}

// TestRedundantAs flags a nil check made redundant by a following errors.As.
func TestRedundantAs(t *testing.T) {
	err := doThing()

	var target *MyErr
	if err == nil { // want `redundant err == nil check`
		t.Fatalf("expected error")
	}

	if !errors.As(err, &target) {
		t.Errorf("want MyErr")
	}
}

// TestRedundantAsType flags a nil check made redundant by errors.AsType.
func TestRedundantAsType(t *testing.T) {
	err := doThing()
	if err == nil { // want `redundant err == nil check`
		t.Fatal("expected error")
	}

	if _, ok := errors.AsType[*MyErr](err); !ok {
		t.Errorf("want MyErr")
	}
}

// TestRedundantReversed flags `nil == err` followed by errors.Is.
func TestRedundantReversed(t *testing.T) {
	err := doThing()
	if nil == err { // want `redundant err == nil check`
		t.Error("expected error")
	}

	if !errors.Is(err, ErrSentinel) {
		t.Errorf("want sentinel")
	}
}

// TestIsNilTarget is not flagged: errors.Is(err, nil) is itself the nil check.
func TestIsNilTarget(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if !errors.Is(err, nil) {
		t.Errorf("want non-nil error")
	}
}

// TestDifferentVar is not flagged: the errors.Is runs on a different variable.
func TestDifferentVar(t *testing.T) {
	err := doThing()
	other := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if !errors.Is(other, ErrSentinel) {
		t.Errorf("want sentinel")
	}
}

// TestNotAdjacent is not flagged: a statement separates the two checks.
func TestNotAdjacent(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	_ = err

	if !errors.Is(err, ErrSentinel) {
		t.Errorf("want sentinel")
	}
}

// TestPlainAs is not flagged: no preceding nil check.
func TestPlainAs(t *testing.T) {
	err := doThing()

	var target *MyErr
	if !errors.As(err, &target) {
		t.Errorf("want MyErr")
	}
}

// helperReturns is not flagged: the nil branch does real work, not a test
// failure, so it is a production-style happy path rather than an assertion.
func helperReturns() error {
	err := doThing()
	if err == nil {
		return nil
	}

	if !errors.Is(err, ErrSentinel) {
		return err
	}

	return nil
}

// TestRedundantAsTypeOr flags the nil check when the follow-up fails on
// `!ok || ...`, since a nil err makes ok false and the condition true.
func TestRedundantAsTypeOr(t *testing.T) {
	err := doThing()
	if err == nil { // want `redundant err == nil check`
		t.Fatal("expected error")
	}

	if target, ok := errors.AsType[*MyErr](err); !ok || target.msg != "boom" {
		t.Errorf("want MyErr boom")
	}
}

// TestMatchedAsTypeFails is not flagged: the follow-up fails only when err is
// a MyErr, so a nil err would pass it and the nil check is what catches nil.
func TestMatchedAsTypeFails(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if _, ok := errors.AsType[*MyErr](err); ok {
		t.Fatal("must not be MyErr")
	}
}

// TestMatchedIsFails is not flagged: errors.Is(nil, ErrSentinel) is false, so
// the follow-up passes a nil err.
func TestMatchedIsFails(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if errors.Is(err, ErrSentinel) {
		t.Fatal("must not be the sentinel")
	}
}

// TestMatchedAsFails is not flagged: errors.As finds no target in a nil err,
// so the follow-up passes it.
func TestMatchedAsFails(t *testing.T) {
	err := doThing()

	var target *MyErr
	if err == nil {
		t.Fatal("expected error")
	}

	if errors.As(err, &target) {
		t.Fatal("must not be MyErr")
	}
}

// TestNoMatchOnlyLogs is not flagged: the follow-up runs for a nil err but only
// logs, so without the nil check the test would pass.
func TestNoMatchOnlyLogs(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if !errors.Is(err, ErrSentinel) {
		t.Logf("not the sentinel: %v", err)
	}
}

// verbose gates the conditional failures below.
var verbose bool

// TestNoMatchFailsConditionally is not flagged: the follow-up fails only when
// verbose is set, so a nil err can pass it.
func TestNoMatchFailsConditionally(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if !errors.Is(err, ErrSentinel) {
		if verbose {
			t.Fatal("not the sentinel")
		}
	}
}

// TestNoMatchOrFailsConditionally is not flagged: the condition is true for a
// nil err, but the body fails only on the verbose path.
func TestNoMatchOrFailsConditionally(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if !errors.Is(err, ErrSentinel) || verbose {
		if verbose {
			t.Error("not the sentinel")
		}
	}
}

// TestNoMatchFailsInClosure is not flagged: the failing call sits in a closure
// that never runs.
func TestNoMatchFailsInClosure(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if !errors.Is(err, ErrSentinel) {
		_ = func() { t.Fatal("never called") }
	}
}

// TestNoMatchReturnsFirst is not flagged: the body can return before it fails.
func TestNoMatchReturnsFirst(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if !errors.Is(err, ErrSentinel) {
		if verbose {
			return
		}

		t.Fatal("not the sentinel")
	}
}

// TestRedundantAfterLog flags the nil check: a log before the unconditional
// failure does not stop a nil err from failing the test.
func TestRedundantAfterLog(t *testing.T) {
	err := doThing()
	if err == nil { // want `redundant err == nil check`
		t.Fatal("expected error")
	}

	if !errors.Is(err, ErrSentinel) {
		t.Logf("got %v", err)
		t.Fatal("not the sentinel")
	}
}

// TestRedundantElse flags the nil check: errors.Is is false for a nil err, so
// the else branch always runs and fails.
func TestRedundantElse(t *testing.T) {
	err := doThing()
	if err == nil { // want `redundant err == nil check`
		t.Fatal("expected error")
	}

	if errors.Is(err, ErrSentinel) {
		t.Log("sentinel")
	} else {
		t.Fatal("not the sentinel")
	}
}

// TestRedundantElseAsType flags the nil check: ok is false for a nil err.
func TestRedundantElseAsType(t *testing.T) {
	err := doThing()
	if err == nil { // want `redundant err == nil check`
		t.Fatal("expected error")
	}

	if target, ok := errors.AsType[*MyErr](err); ok {
		t.Log(target.msg)
	} else {
		t.Fatal("want MyErr")
	}
}

// TestElseFailsConditionally is not flagged: the else branch fails only when
// verbose is set.
func TestElseFailsConditionally(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if errors.Is(err, ErrSentinel) {
		t.Log("sentinel")
	} else {
		if verbose {
			t.Fatal("not the sentinel")
		}
	}
}

// TestElseNilTarget is not flagged: errors.Is(nil, nil) is true, so a nil err
// takes the first branch and the else never fails it.
func TestElseNilTarget(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if errors.Is(err, nil) {
		t.Log("nil")
	} else {
		t.Fatal("not nil")
	}
}

// wrapOrSentinel turns a nil err into the sentinel, so a check after it no
// longer sees the err the nil check saw.
func wrapOrSentinel(err error) error {
	if err == nil {
		return ErrSentinel
	}

	return err
}

// TestInitReassignsErr is not flagged: the follow-up's init replaces err, so
// a nil err from doThing becomes the sentinel and passes the follow-up.
func TestInitReassignsErr(t *testing.T) {
	err := doThing()
	if err == nil {
		t.Fatal("expected error")
	}

	if err = wrapOrSentinel(err); !errors.Is(err, ErrSentinel) {
		t.Fatal("not the sentinel")
	}
}
