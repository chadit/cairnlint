package cfgfieldname

import (
	"crypto/tls"

	"cfgfieldname/config"
)

// Config is the unqualified type the fields below point to.
type Config struct {
	Host string
}

// Options is a settings type with a name the rule does not cover.
type Options struct {
	Verbose bool
}

// Flagged: a pointer to the package's own Config.
type Server struct {
	name string
	cfg  *Config // want `struct field cfg only shortens its type; name what the configuration is for, such as imageConfig`
}

// Flagged: a pointer to another package's Config.
type Loader struct {
	cfg *config.Config // want `struct field cfg only shortens its type`
}

// Flagged: a Config from the standard library.
type Dialer struct {
	cfg *tls.Config // want `struct field cfg only shortens its type`
}

// Flagged: only cfg, not the other name declared in the same field.
type Merger struct {
	base, cfg *Config // want `struct field cfg only shortens its type`
}

// Flagged: a struct written on one line.
type Holder struct{ cfg *Config } // want `struct field cfg only shortens its type`

// Flagged: an anonymous struct type.
var defaults struct {
	cfg *Config // want `struct field cfg only shortens its type`
}

// Not flagged: the name says what the configuration is for.
type Builder struct {
	imageConfig *config.Config
}

// Not flagged: a Config held by value.
type ByValue struct {
	cfg Config
}

// Not flagged: a pointer to a type with another name.
type Runner struct {
	cfg *Options
}

// Not flagged: a slice of Config pointers.
type Fleet struct {
	cfg []*Config
}

// Not flagged: an embedded Config has no name of its own.
type Embedded struct {
	*Config
}

// Not flagged: a var group member is written like a field but is a variable.
var (
	cfg *Config
)

// Not flagged: a var group inside a function.
func current() *config.Config {
	var (
		cfg *config.Config
	)

	return cfg
}

// Not flagged: a parameter on its own line is written like a field.
func open(
	cfg *Config,
) string {
	return cfg.Host
}

// Not flagged: a receiver.
func (cfg *Config) Address() string {
	return cfg.Host
}

// Not flagged: a named result.
func load() (cfg *Config) {
	return &Config{Host: "localhost"}
}
