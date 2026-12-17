package main

import "errors"

// errNoPublishTime reports a version whose publish time could not be found.
var errNoPublishTime = errors.New("no publish time found")

// errNoPin reports a Makefile that does not assign the pin this program moves.
var errNoPin = errors.New("the Makefile pins no version")

var (
	// errIndexStuck reports a full page whose entries all carry the time it was
	// asked for, so asking again from that time would return it forever.
	errIndexStuck = errors.New("the module index did not advance past")

	// errIndexBehind reports an index that still ended, after indexWait, before
	// the versions were fetched. A version missing from it could be one the
	// proxy first cached seconds ago, so nothing missing can count as old.
	errIndexBehind = errors.New("the module index has not caught up")

	// errIndexStatus reports an answer that is not a 200, so an error page is
	// never read as an empty feed.
	errIndexStatus = errors.New("unexpected HTTP status from the module index")

	// errTransient marks a failure that may not repeat: a transport error, a
	// body that broke partway, or a 5xx.
	errTransient = errors.New("transient")
)
