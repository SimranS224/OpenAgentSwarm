//go:build unix

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// homeOwned refuses a person home, or a file in it, that isn't this user's alone: owned by another user, writable by
// its group or others, or, inside it, a link. Whoever can write the home can swap the key a binding binds.
func homeOwned(home string) error {
	fi, err := os.Stat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("the person home %s isn't a folder", home)
	}
	if err := ownedByMe(home, fi); err != nil {
		return err
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(home, e.Name())
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a link, and a person home holds only its own files: remove it", p)
		}
		if err := ownedByMe(p, fi); err != nil {
			return err
		}
	}
	return nil
}

func ownedByMe(p string, fi os.FileInfo) error {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s belongs to another user (uid %d), and a person home is its user's alone: log in to "+
			"the person's own account to use it", p, st.Uid)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%s is writable by others (%v), and whoever can write a person home can swap its key: "+
			"oas person init fixes the home's permissions, or chmod go-w it", p, fi.Mode().Perm())
	}
	return nil
}

// fixHomePerms takes write from group and others on the home and on each file in it this user owns, and every right
// from them on a private key: what oas person init sets right in a home that exists.
func fixHomePerms(home string) error {
	fi, err := os.Stat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !fi.IsDir() || !mine(fi) {
		return err
	}
	if err := os.Chmod(home, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		return err
	}
	for _, e := range entries {
		p := filepath.Join(home, e.Name())
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() || !mine(fi) {
			continue
		}
		perm := fi.Mode().Perm() &^ 0o077
		if strings.HasSuffix(e.Name(), ".pub") {
			perm = fi.Mode().Perm() &^ 0o022
		}
		if perm != fi.Mode().Perm() {
			if err := os.Chmod(p, perm); err != nil {
				return err
			}
		}
	}
	return nil
}

func mine(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
