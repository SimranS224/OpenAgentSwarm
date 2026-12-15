//go:build !unix

package main

import "os"

// socketMine checks only that the socket is there where a file's owner isn't read: on Windows the membership folder
// it is in sits in the user's profile, whose access list keeps it to the user.
func socketMine(path string) error {
	_, err := os.Lstat(path)
	return err
}
