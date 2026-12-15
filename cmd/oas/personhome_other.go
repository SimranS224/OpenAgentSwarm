//go:build !unix && !windows

package main

// homeOwned checks nothing where files carry no Unix owner and mode.
func homeOwned(home string) error { return nil }

// fixHomePerms changes nothing where files carry no Unix mode.
var fixHomePerms = func(home string) error { return nil }

// homePlace checks nothing where files carry no Unix owner and mode.
func homePlace(home string) error { return nil }
