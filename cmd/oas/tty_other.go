//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package main

// isTTY is false where this build can't ask: the person's own decisions then need OAS_PERSON=1.
func isTTY(fd uintptr) bool { return false }

// readHidden can't turn echo off here; the password shows as it is typed (pass --password-env to avoid that).
func readHidden(fd uintptr) (string, error) { return readLine() }
