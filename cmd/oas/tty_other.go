//go:build !linux && !darwin

package main

// isTTY is false where this build can't ask: the person's own decisions then need OAS_PERSON=1.
func isTTY(fd uintptr) bool { return false }
