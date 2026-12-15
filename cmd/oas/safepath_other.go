//go:build !unix && !windows

package main

import "errors"

// safePath refuses every program where this build can't tell who may write it.
func safePath(path string) (string, error) {
	return "", errors.New("this build can't tell who may write " + path)
}
