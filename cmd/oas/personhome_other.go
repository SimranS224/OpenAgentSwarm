//go:build !unix

package main

// homeOwned checks nothing where files carry no Unix owner and mode. On Windows the default person home is in the
// user's profile, whose access list keeps it to the user.
func homeOwned(home string) error { return nil }

// fixHomePerms changes nothing where files carry no Unix mode.
func fixHomePerms(home string) error { return nil }
