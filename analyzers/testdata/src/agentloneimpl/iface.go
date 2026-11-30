package agentloneimpl

// Storer loads a record by id.
type Storer interface { // want `^\[agent\] interface Storer has exactly one implementing type in this package \(fileStore\); no type in its external test package has all its methods, matched by name and parameter and result count through methods it declares or embeds from that package or this one, and other packages are not counted, so search the module for a second implementation or a test double before using fileStore directly$`
	Load(id string) ([]byte, error)
}

var _ Storer = (*fileStore)(nil)

type fileStore struct{ root string }

// Load reads the record from the configured root.
func (f *fileStore) Load(id string) ([]byte, error) {
	return []byte(f.root + id), nil
}

// Notifier has two implementations, so the count clears it.
type Notifier interface {
	Notify(msg string) error
}

type emailNotifier struct{}

// Notify sends the message by mail.
func (emailNotifier) Notify(msg string) error {
	return nil
}

type smsNotifier struct{}

// Notify sends the message by text.
func (smsNotifier) Notify(msg string) error {
	return nil
}

// Empty carries no method set, so there is nothing to count.
type Empty interface{}

// Unimplemented has no implementation in this package, so the count is zero
// and the analyzer stays quiet rather than guessing about other packages.
type Unimplemented interface {
	Reticulate(splines int) error
}

// Clock has one implementation here and a double in the external test
// package, whose methods cover Clock by name, so the double clears it.
type Clock interface {
	Now() int64
}

type systemClock struct{}

// Now returns a fixed instant so the fixture needs no imports.
func (systemClock) Now() int64 {
	return 1
}

// Fetcher has one implementation here and a second in the remote package.
// This pass cannot see the remote package, so it still reports, and the
// message must not claim the remote one does not exist.
type Fetcher interface { // want `^\[agent\] interface Fetcher has exactly one implementing type in this package \(diskFetcher\); no type in its external test package has all its methods, matched by name and parameter and result count through methods it declares or embeds from that package or this one, and other packages are not counted, so search the module for a second implementation or a test double before using diskFetcher directly$`
	Fetch(key string) string
}

type diskFetcher struct{ dir string }

// Fetch joins the key onto the directory.
func (d diskFetcher) Fetch(key string) string {
	return d.dir + key
}

// Mailer has one implementation here. The external test package splits its
// methods across two types, and neither covers both names, so it reports.
type Mailer interface { // want `^\[agent\] interface Mailer has exactly one implementing type in this package \(smtpMailer\); no type in its external test package has all its methods`
	Send(msg string) error
	Close() error
}

type smtpMailer struct{ sendErr error }

// Send reports the error the mailer was built with.
func (m smtpMailer) Send(msg string) error {
	return m.sendErr
}

// Close has nothing to release for a connectionless sender.
func (smtpMailer) Close() error {
	return nil
}

// Pairer has one implementation here and a double in the external test
// package whose receiver has two type parameters, so the double clears it.
type Pairer interface {
	Pair() string
}

type fixedPair struct{ left, right string }

// Pair joins the two halves.
func (p fixedPair) Pair() string {
	return p.left + p.right
}

// getter has an unexported method, which no external test type can
// implement, so a same-named method there does not clear it.
type getter interface { // want `^\[agent\] interface getter has exactly one implementing type in this package \(cell\); it has an unexported method`
	get() int
}

type cell struct{ v int }

// get returns the stored value.
func (c cell) get() int { return c.v }

// Runner has one implementation here. The external test package's table
// helper is also named Run, but it takes a *testing.T and returns nothing.
type Runner interface { // want `^\[agent\] interface Runner has exactly one implementing type in this package \(jobRunner\); no type in its external test package`
	Run(job string) error
}

type jobRunner struct{ jobs []string }

// Run queues the job.
func (r *jobRunner) Run(job string) error {
	r.jobs = append(r.jobs, job)

	return nil
}

// Archiver's only double sits in an external test file that no build
// includes, so it does not clear the finding.
type Archiver interface { // want `^\[agent\] interface Archiver has exactly one implementing type in this package \(tarArchiver\); no type in its external test package`
	Archive(name string) error
}

type tarArchiver struct{ names []string }

// Archive records the name.
func (a *tarArchiver) Archive(name string) error {
	a.names = append(a.names, name)

	return nil
}

// Pinger has one implementation here and a double in the external test
// package that gets Name by embedding a type declared there.
type Pinger interface {
	Ping() error
	Name() string
}

type netPinger struct {
	host    string
	pingErr error
}

// Ping reports the error the pinger was built with.
func (p netPinger) Ping() error { return p.pingErr }

// Name returns the host.
func (p netPinger) Name() string { return p.host }

// Publisher has one implementation here and a partial fake in the external
// test package that embeds Publisher itself, which covers it.
type Publisher interface {
	Publish(topic string) error
	Flush() error
}

type queuePublisher struct{ queue []string }

// Publish queues the topic.
func (q *queuePublisher) Publish(topic string) error {
	q.queue = append(q.queue, topic)

	return nil
}

// Flush empties the queue.
func (q *queuePublisher) Flush() error {
	q.queue = q.queue[:0]

	return nil
}

// Subscriber is covered through an aliased import and a local interface
// that embeds it.
type Subscriber interface {
	Subscribe(topic string) error
}

type topicSubscriber struct{ topics []string }

// Subscribe records the topic.
func (s *topicSubscriber) Subscribe(topic string) error {
	s.topics = append(s.topics, topic)

	return nil
}

// Source's only external test type gets Read by embedding io.Reader from
// another package, which the scan does not follow, so it stays reported.
type Source interface { // want `^\[agent\] interface Source has exactly one implementing type in this package \(bufSource\); no type in its external test package has all its methods`
	Read(p []byte) (int, error)
}

type bufSource struct{ data []byte }

// Read copies the buffered data.
func (b *bufSource) Read(p []byte) (int, error) {
	return copy(p, b.data), nil
}
