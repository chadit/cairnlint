//go:build ignore

package agentloneimpl_test

// fakeArchiver would cover Archiver, but no build includes this file.
type fakeArchiver struct{}

// Archive drops the name.
func (fakeArchiver) Archive(string) error { return nil }
