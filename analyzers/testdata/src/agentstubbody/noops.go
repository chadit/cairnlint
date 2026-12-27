package agentstubbody

import (
	"context"
	"net/http"
	"os/exec"
)

// nopInstrumentation satisfies the instrumentation interface when metrics are off.
type nopInstrumentation struct{}

// Plugin runs an external command.
type Plugin struct{}

// Span is a trace span that is never recorded.
type Span struct{}

// Journal is an append-only log.
type Journal struct{}

// NopBufferPool allocates a buffer for every request.
type NopBufferPool struct{}

// ActionSettled does nothing.
func (nopInstrumentation) ActionSettled(context.Context, *Store) {}

// BudgetSpend is called for every charge, and when metrics are off it does
// nothing.
func (nopInstrumentation) BudgetSpend(context.Context, string, float64, float64) {}

// BudgetExceeded has no effect when metrics are off.
func (nopInstrumentation) BudgetExceeded(context.Context, string, string) {}

// groupProcess is a no-op on Windows.
func groupProcess(_ *exec.Cmd) {
	// SysProcAttr has no Setpgid field on Windows, so there is nothing to set.
}

// configureProcessTree is a noop on Windows.
func (*Plugin) configureProcessTree() {
}

// endRemaining does not do anything on Windows.
func endRemaining(*exec.Cmd) {
}

// killGroupOnCancel has no implementation on Windows.
func killGroupOnCancel(*exec.Cmd) {
}

// End does nothing.
func (Span) End(...int) {}

// AddEvent is a no op for a span that is never recorded.
func (Span) AddEvent(string) {}

// SetStatus performs no operation on a span that is never recorded.
func (Span) SetStatus(_ int, _ string) {}

// SetName and the other setters do nothing on a span that is never recorded.
func (Span) SetName(string) {}

// RecordError adds no behavior to a span that is never recorded.
func (Span) RecordError(error) {}

// AddLink is an empty implementation for a span that is never recorded.
func (Span) AddLink(string) {}

// SetAttributes is non-functional on a span that is never recorded.
func (Span) SetAttributes(...string) {}

// SetKind and the other setters are no-ops on a span that is never recorded.
func (Span) SetKind(int) {}

// Sync writes the store to disk.
func (s *Store) Sync() { // want `implement it or drop the claim`
}

// Publish sends the message to every subscriber.
func Publish(message string) { // want `implement it or drop the claim`
}

// Compact does nothing.
func (s *Store) Compact() { // want `implement it or drop the claim`
}

// Trace does nothing.
func Trace(message string) { // want `implement it or drop the claim`
}

// Annotate does nothing.
func Annotate(_ int, message string) { // want `implement it or drop the claim`
}

// Warm does nothing.
func Warm() { // want `implement it or drop the claim`
}

// Sync writes the journal to disk.
func (*Journal) Sync() { // want `implement it or say "does nothing" in the doc`
}

// Broadcast sends the message to every subscriber.
func Broadcast(_ string) { // want `implement it or say "does nothing" in the doc`
}

// configureServer is called once the server is initialized but not yet
// running. Configuration changes belong here.
func configureServer(_ *http.Server, _, _ string) { // want `implement it or say "does nothing" in the doc`
}

// Put returns a buffer to the pool.
func (NopBufferPool) Put(*[]byte) { // want `implement it or say "does nothing" in the doc`
}

// ActionStarted records nothing.
func (nopInstrumentation) ActionStarted(context.Context) { // want `implement it or say "does nothing" in the doc`
}
