// Package linedir checks that the external test scan finds its directory from
// the real file path, even when the first file carries a //line directive.
package linedir

// Parser has one implementation here and a double in the external test
// package, so it is not reported.
type Parser interface {
	Parse(src string) (int, error)
}

type grammarParser struct{ rules int }

// Parse reports the configured rule count.
func (g grammarParser) Parse(src string) (int, error) {
	return g.rules + len(src), nil
}
