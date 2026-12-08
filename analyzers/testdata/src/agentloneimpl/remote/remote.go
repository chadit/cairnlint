// Package remote holds a second Fetcher implementation in another package.
package remote

import "agentloneimpl"

// cacheFetcher is a second Fetcher. The declaring package's pass cannot see
// it, so only the count across every package finds it.
type cacheFetcher struct{ entries map[string]string }

// Fetch returns the cached value for key.
func (c cacheFetcher) Fetch(key string) string {
	return c.entries[key]
}

var _ agentloneimpl.Fetcher = cacheFetcher{}
