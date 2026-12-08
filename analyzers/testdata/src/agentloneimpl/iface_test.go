package agentloneimpl_test

import (
	"agentloneimpl"
	"io"
	"testing"
)

// fakeClock is the test double for Clock that the declaring package's pass
// cannot see.
type fakeClock struct{ now int64 }

// Now returns the instant the test set.
func (f fakeClock) Now() int64 {
	return f.now
}

var _ agentloneimpl.Clock = fakeClock{}

// halfMailer has Mailer's Send but not its Close.
type halfMailer struct{ sent []string }

// Send records the message.
func (h *halfMailer) Send(msg string) error {
	h.sent = append(h.sent, msg)

	return nil
}

// closeOnly has Mailer's Close but not its Send, so neither type alone covers
// the interface.
type closeOnly struct{ closed bool }

// Close records that it ran.
func (c *closeOnly) Close() error {
	c.closed = true

	return nil
}

// pairDouble covers Pairer through a receiver with two type parameters.
type pairDouble[K comparable, V any] struct{ seen map[K]V }

// Pair reports how many entries the double holds.
func (p *pairDouble[K, V]) Pair() string {
	return string(rune('0' + len(p.seen)))
}

// cache declares get, but an external test type cannot implement getter.
type cache struct{ hits int }

func (c cache) get() int { return c.hits }

// testCase is a table row whose Run helper is not a Runner double.
type testCase struct{ name string }

// Run runs the row as a subtest.
func (tc testCase) Run(t *testing.T) {
	t.Run(tc.name, func(*testing.T) {})
}

// named supplies Name to the doubles that embed it.
type named struct{ label string }

// Name returns the label.
func (n named) Name() string { return n.label }

// fakePinger gets Name from the embedded named, so it covers Pinger.
type fakePinger struct {
	*named
	pings int
}

// Ping counts the call.
func (f *fakePinger) Ping() error {
	f.pings++

	return nil
}

// partialPublisher embeds the interface under test and overrides one method,
// the usual partial fake, so it covers Publisher.
type partialPublisher struct {
	agentloneimpl.Publisher
	topics []string
}

// Publish records the topic.
func (p *partialPublisher) Publish(topic string) error {
	p.topics = append(p.topics, topic)

	return nil
}

// readerDouble gets Read from io.Reader, a type from another package that the
// name scan does not follow. The type check does, so it clears Source.
type readerDouble struct {
	io.Reader
}
