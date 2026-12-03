package main

import "errors"

var (
	// errHeld reports that a commit since the last release failed the owner
	// check, after its annotations are written.
	errHeld         = errors.New("release held")
	errMissingFlag  = errors.New("missing required flag")
	errMissingSHA   = errors.New("commit record has no sha")
	errMissingPulls = errors.New("commit record has no pull request list")
)
