package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// defaultIndex is the Go module index, which records when proxy.golang.org
// first cached each module version.
const defaultIndex = "https://index.golang.org"

// indexPageSize is the most entries the index returns in one page.
const indexPageSize = 2000

// freshParam carries a value no earlier request used. The index is served
// through a cache keyed on the URL that keeps an answer for five minutes, so
// asking again for the page that ended the last read would return the copy
// from before the versions this run just fetched were recorded.
const freshParam = "fresh"

// nonceBase is the base the fresh value is written in, chosen only for a
// short URL.
const nonceBase = 36

// indexTries is how many times one page is asked for before the read fails.
// A read of three days of the feed sometimes meets a reset stream or a 5xx,
// and one of those should not cost the whole run.
const indexTries = 3

// indexRetryWait is the pause before a page is asked for again. A reset
// stream or a 5xx from the feed clears in seconds or not at all.
const indexRetryWait = 2 * time.Second

// indexWait bounds how long a read keeps polling an index that ends before
// the versions were fetched. The index records new versions within seconds,
// so a longer wait means the feed has stalled.
const indexWait = 2 * time.Minute

// indexPollInterval is the longest pause between two reads of an index that
// has not yet recorded anything at or after the time it must reach.
const indexPollInterval = 5 * time.Second

// indexRequestTimeout bounds one page fetch, its body included.
const indexRequestTimeout = time.Minute

// maxIndexPageBytes caps one page. A full page of 2000 entries is about 250
// KB, and the cap keeps a broken answer from filling memory.
const maxIndexPageBytes = 16 << 20

// indexEntry is one line of the index feed.
type indexEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Path      string    `json:"path"`
	Version   string    `json:"version"`
}

// moduleIndex records every module version proxy.golang.org first cached
// after the cutoff. A proxy .info time is the commit time, which a publisher
// sets, so a tag pushed today on an old commit passes a check of it alone. A
// version missing from the record was cached before the cutoff.
type moduleIndex struct {
	log    *slog.Logger
	client *http.Client
	seen   map[string]time.Time
	since  time.Time
	url    string
}

// newModuleIndex starts reading at cutoff, because a version the index lists
// earlier is already old enough.
func newModuleIndex(logger *slog.Logger, indexURL string, cutoff time.Time) *moduleIndex {
	return &moduleIndex{
		log:    logger,
		client: &http.Client{Timeout: indexRequestTimeout},
		seen:   map[string]time.Time{},
		since:  cutoff,
		url:    indexURL,
	}
}

// firstSeen returns when the proxy first cached a path@version query, and
// false when that was before the cutoff.
func (x *moduleIndex) firstSeen(query string) (time.Time, bool) {
	cached, recorded := x.seen[query]

	return cached, recorded
}

// catchUp reads the index on from where the last read stopped until it holds
// an entry stamped after the index answered the first page. Every .info fetch
// before the call came before that answer, so the record then holds what they
// made the proxy cache. A shorter index is read again until indexWait ends.
func (x *moduleIndex) catchUp(ctx context.Context) error {
	var reached, deadline time.Time

	x.log.Info("reading the module index", "from", x.since.UTC().Format(time.RFC3339))

	for pages := 1; ; pages++ {
		count, answered, err := x.readPage(ctx)
		if err != nil {
			return err
		}

		// The Date header counts whole seconds, so the second after it is the
		// earliest time sure to follow the fetches.
		if reached.IsZero() {
			reached = answered.Add(time.Second)
		}

		if count == indexPageSize {
			continue
		}

		if !x.since.Before(reached) {
			x.log.Info("read the module index", "pages", pages, "through", x.since.UTC().Format(time.RFC3339))

			return nil
		}

		if deadline.IsZero() {
			deadline = time.Now().Add(indexWait)
		}

		if err := x.wait(ctx, deadline, reached); err != nil {
			return err
		}
	}
}

// wait pauses before the next read of an index that ends before reached, and
// fails once the deadline has passed.
func (x *moduleIndex) wait(ctx context.Context, deadline, reached time.Time) error {
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return fmt.Errorf("%w: it ends at %s, and the versions were fetched before %s",
			errIndexBehind, x.since.UTC().Format(time.RFC3339Nano), reached.UTC().Format(time.RFC3339))
	}

	x.log.Info("the module index ends before the versions were fetched; reading it again",
		"index_end", x.since.UTC().Format(time.RFC3339Nano), "fetched_before", reached.UTC().Format(time.RFC3339))

	return pause(ctx, min(remaining, indexPollInterval))
}

// readPage reads one page from the current position, records it, and returns
// its length and when the index answered. The feed's since is inclusive, so
// the newest entry comes back first on the next page, which is harmless for a
// record keyed on it.
func (x *moduleIndex) readPage(ctx context.Context) (int, time.Time, error) {
	started := x.since

	entries, answered, err := x.fetchPage(ctx)
	if err != nil {
		return 0, time.Time{}, err
	}

	for _, entry := range entries {
		x.since = latest(x.since, entry.Timestamp)
		x.seen[entry.Path+"@"+entry.Version] = entry.Timestamp
	}

	if len(entries) == indexPageSize && !x.since.After(started) {
		return 0, time.Time{}, fmt.Errorf("%w %s", errIndexStuck, started.UTC().Format(time.RFC3339Nano))
	}

	return len(entries), answered, nil
}

// latest returns a when the two times are equal.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}

	return a
}

// fetchPage asks for the page that starts at the current position up to
// indexTries times. A transient failure is tried again after indexRetryWait;
// anything else, a 4xx included, fails at once.
func (x *moduleIndex) fetchPage(ctx context.Context) ([]indexEntry, time.Time, error) {
	for try := 1; ; try++ {
		entries, answered, err := x.tryPage(ctx)
		if err == nil || !errors.Is(err, errTransient) {
			return entries, answered, err
		}

		if try == indexTries {
			return nil, time.Time{}, fmt.Errorf("read the module index from %s, %d tries: %w",
				x.since.UTC().Format(time.RFC3339Nano), indexTries, err)
		}

		x.log.Info("an index page read failed; trying it again", "try", try, "error", err)

		if err := pause(ctx, indexRetryWait); err != nil {
			return nil, time.Time{}, err
		}
	}
}

// tryPage reads one page to its end, or returns nothing.
func (x *moduleIndex) tryPage(ctx context.Context) ([]indexEntry, time.Time, error) {
	query := url.Values{}
	query.Set("since", x.since.UTC().Format(time.RFC3339Nano))
	query.Set("limit", strconv.Itoa(indexPageSize))
	query.Set(freshParam, strconv.FormatInt(time.Now().UnixNano(), nonceBase))

	target := x.url + "/index?" + query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("build a request for %s: %w", target, err)
	}

	response, err := x.client.Do(request) // #nosec G704 -- the index URL comes from the -index flag, not from input
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("%w: fetch %s: %w", errTransient, target, err)
	}

	defer func() { _ = response.Body.Close() }()

	if statusErr := checkStatus(response.StatusCode, target); statusErr != nil {
		return nil, time.Time{}, statusErr
	}

	entries, err := decodePage(response.Body, target)
	if err != nil {
		return nil, time.Time{}, err
	}

	return entries, answeredAt(response.Header), nil
}

// checkStatus marks a status of 500 or more as transient. The fetchPage loop
// retries only transient errors, for up to indexTries tries in all. Any other
// status besides 200 fails at once.
func checkStatus(status int, target string) error {
	switch {
	case status == http.StatusOK:
		return nil
	case status >= http.StatusInternalServerError:
		return fmt.Errorf("%w: %w: %s answered %d", errIndexStatus, errTransient, target, status)
	default:
		return fmt.Errorf("%w: %s answered %d", errIndexStatus, target, status)
	}
}

// decodePage marks a parse error as transient, because a page cut off inside
// an entry can arrive whole on the next request.
func decodePage(body io.Reader, target string) ([]indexEntry, error) {
	decoder := json.NewDecoder(io.LimitReader(body, maxIndexPageBytes))
	entries := make([]indexEntry, 0, indexPageSize)

	for {
		var entry indexEntry

		err := decoder.Decode(&entry)
		if errors.Is(err, io.EOF) {
			return entries, nil
		}

		if err != nil {
			return nil, fmt.Errorf("%w: parse %s at entry %d: %w", errTransient, target, len(entries)+1, err)
		}

		entries = append(entries, entry)
	}
}

// answeredAt reads the index server's own clock from the Date header, so a
// local clock that runs behind cannot end a read before the fetches were
// recorded. It falls back on the local clock when the header is missing.
func answeredAt(header http.Header) time.Time {
	if answered, err := http.ParseTime(header.Get("Date")); err == nil {
		return answered
	}

	return time.Now()
}

// pause waits for d, and gives up when the context ends first.
func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return fmt.Errorf("wait for the module index: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}
