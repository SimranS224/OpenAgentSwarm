//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package main

import "errors"

// openTTY can't open the person's terminal where this build doesn't know how, so person-key commands refuse.
func openTTY() (personTerm, error) {
	return nil, errors.New("this build can't open the terminal apart from stdin")
}
