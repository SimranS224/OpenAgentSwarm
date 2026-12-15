//go:build unix && !darwin

package main

// aclWritable has nothing to add to the mode on Linux, whose POSIX access lists can't grant a named user or group
// more than the mode's group bits; FreeBSD's NFSv4 lists, which can, aren't read.
func aclWritable(string) error { return nil }
