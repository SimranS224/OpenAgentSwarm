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
// its group or others, by mode or by an access list, a link, or, inside it, a link; and a home homePlace refuses.
// Whoever can write the home, or rename a folder above it, can swap the key a binding binds.
func homeOwned(home string) error {
	if err := homePlace(home); err != nil {
		return err
	}
	fi, err := os.Lstat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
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

// homePlace refuses a person home that is a link or isn't a folder, or that sits in a folder a user other than root
// and this one can change: what init checks before it changes anything in the home, so it changes nothing a link
// points to.
func homePlace(home string) error {
	if err := homeFolders(home); err != nil {
		return fmt.Errorf("the person home %s: %w, and whoever can change a folder above a person home can swap the "+
			"folder itself: keep it in your own home folder, or chmod g-w,o-w that folder", home, err)
	}
	fi, err := os.Lstat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("the person home %s is a link: name the folder it points to with %s", home, personHomeEnv)
	}
	if !fi.IsDir() {
		return fmt.Errorf("the person home %s isn't a folder", home)
	}
	return nil
}

// homeFolders checks the folders above home that exist, links resolved, by safeFolders' rule for a home.
func homeFolders(home string) error {
	for p := resolvedPath(filepath.Dir(home)); ; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil {
			return safeFolders(p, homeRule)
		}
		if filepath.Dir(p) == p {
			return nil
		}
	}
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
	return aclWritable(p)
}

// fixHomePerms takes write from group and others on the home and on each file in it this user owns, and every right
// from them on a private key: what oas person init sets right in a home that exists.
func fixHomePerms(home string) error {
	fi, err := os.Lstat(home)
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
		if err := fixFilePerm(filepath.Join(home, e.Name()), strings.HasSuffix(e.Name(), ".pub")); err != nil {
			return err
		}
	}
	return nil
}

// fixFilePerm takes write, and for a file that isn't public read, from the group and others on a regular file of
// this user's, through a descriptor opened without following a link, so a link in the home changes nothing it points
// to. A file it can't open is left for homeOwned to judge.
func fixFilePerm(p string, public bool) error {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !mine(fi) {
		return nil
	}
	perm := fi.Mode().Perm() &^ 0o077
	if public {
		perm = fi.Mode().Perm() &^ 0o022
	}
	if perm == fi.Mode().Perm() {
		return nil
	}
	return f.Chmod(perm)
}

func mine(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
