// Package require stands in for testify's package of the same path, because
// fixtures load without a module and skippedclose matches the import path.
package require

// TestingT is the part of testing.TB that a failed check calls.
type TestingT interface {
	Errorf(format string, args ...any)
	FailNow()
}

// Assertions holds the TestingT that its checks fail.
type Assertions struct {
	t TestingT
}

// New returns checks bound to t.
func New(t TestingT) *Assertions { return &Assertions{t: t} }

// NoError fails the test when err is set.
func NoError(t TestingT, err error, _ ...any) {
	if err != nil {
		t.Errorf("unexpected error: %v", err)
		t.FailNow()
	}
}

// Error fails the test when err is nil.
func Error(t TestingT, err error) {
	if err == nil {
		t.Errorf("expected an error")
		t.FailNow()
	}
}

// EqualError fails the test when err is nil or has another text.
func EqualError(t TestingT, err error, text string) {
	if err == nil || err.Error() != text {
		t.Errorf("got error %v, want %q", err, text)
		t.FailNow()
	}
}

// Equal fails the test when actual is another value.
func Equal(t TestingT, expected, actual any) {
	if expected != actual {
		t.Errorf("got %v, want %v", actual, expected)
		t.FailNow()
	}
}

// NotNil fails the test when object is nil.
func NotNil(t TestingT, object any) {
	if object == nil {
		t.Errorf("unexpected nil")
		t.FailNow()
	}
}

// Len fails the test when the text does not have the wanted length.
func (as *Assertions) Len(text string, want int) {
	if len(text) != want {
		as.t.Errorf("%q has length %d, want %d", text, len(text), want)
		as.t.FailNow()
	}
}

// NoError stops the bound test when err is non-nil.
func (as *Assertions) NoError(err error, _ ...any) {
	NoError(as.t, err)
}

// NoErrorf ignores the failure message because only err can end the test.
func (as *Assertions) NoErrorf(err error, _ string, _ ...any) {
	NoError(as.t, err)
}
