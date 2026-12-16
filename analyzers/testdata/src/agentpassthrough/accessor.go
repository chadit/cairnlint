package agentpassthrough

import (
	"io"
	"sync"
	"sync/atomic"
)

// Reader counts the bytes read through it. Count is the only way callers in
// other packages can read the hidden count, so it is not reported.
type Reader struct {
	src            io.Reader
	totalBytesRead atomic.Int64
}

// Read reads from the source and adds to the count.
func (r *Reader) Read(p []byte) (int, error) {
	n, err := r.src.Read(p)
	r.totalBytesRead.Add(int64(n))
	return n, err
}

// Count reports how many bytes have been read.
func (r *Reader) Count() int64 { return r.totalBytesRead.Load() }

// Total wraps one field and every method forwards, so the type is still
// reported even though Value reads a hidden field.
type Total struct { // want `^\[agent\] type Total wraps one field and every one of its 2 methods forwards; callers can hold the wrapped value directly$`
	n atomic.Int64
}

// Add forwards to the wrapped counter.
func (t *Total) Add(delta int64) int64 { return t.n.Add(delta) }

// Value forwards to the wrapped counter.
func (t *Total) Value() int64 { return t.n.Load() }

// Gauge exposes its level, so callers can read it without Current.
type Gauge struct {
	Level atomic.Int64
	peak  int64
}

// Current reads the exported level.
func (g *Gauge) Current() int64 { return g.Level.Load() } // want `^\[agent\] method Gauge\.Current only forwards its arguments to g\.Level\.Load`

// Raise sets the level and tracks the peak.
func (g *Gauge) Raise(level int64) {
	g.Level.Store(level)
	g.peak = max(g.peak, level)
}

// hits is a package-level value, not a field of any receiver.
var hits struct{ total atomic.Int64 }

// Clock reads a hidden field of a value other than its receiver.
type Clock struct {
	ticks int
	name  string
}

// Hits reads the package-level hit count.
func (c *Clock) Hits() int64 { return hits.total.Load() } // want `^\[agent\] method Clock\.Hits only forwards its arguments to hits\.total\.Load`

// Tick advances the clock and labels it.
func (c *Clock) Tick(name string) int {
	c.ticks++
	c.name = name

	return c.ticks
}

// Meter reads the hidden count through a dereferenced receiver in Reading and
// a parenthesized field in Peek, the same field as m.count.Load(), so neither
// read is reported.
type Meter struct {
	count atomic.Int64
	name  string
}

// Reading reports the count through a dereferenced receiver.
func (m *Meter) Reading() int64 { return (*m).count.Load() }

// Peek reports the count through a parenthesized field.
func (m *Meter) Peek() int64 { return (m.count).Load() }

// Rename labels the meter.
func (m *Meter) Rename(name string) { m.name = name }

// Cache calls New, a function field of its hidden pool and not a method, so
// Fresh is still reported.
type Cache struct {
	pool sync.Pool
	hits int
}

// Fresh builds a buffer through the pool's New field.
func (c *Cache) Fresh() any { return c.pool.New() } // want `^\[agent\] method Cache\.Fresh only forwards its arguments to c\.pool\.New`

// Take hands out a pooled buffer and counts the hit.
func (c *Cache) Take() any {
	c.hits++

	return c.pool.Get()
}
