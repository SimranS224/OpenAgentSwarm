//go:build unix

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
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
// from them on a private key: what oas person init sets right in a home that exists. It changes them through
// descriptors opened without following a link, the files' relative to the home's, so neither a home that is a link
// nor a link in it changes what the link points to. A home it can't open is left for homeOwned to judge. Tests swap
// it.
var fixHomePerms = func(home string) error {
	d, err := os.OpenFile(home, os.O_RDONLY|syscall.O_NOFOLLOW|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer d.Close()
	fi, err := d.Stat()
	if err != nil || !mine(fi) {
		return err
	}
	homeOpened(home)
	if err := d.Chmod(0o700); err != nil {
		return err
	}
	names, err := d.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := fixFilePerm(d, name, strings.HasSuffix(name, ".pub")); err != nil {
			return err
		}
	}
	return nil
}

// homeOpened runs once fixHomePerms has opened the home, before it changes anything. Tests swap it to swap the home
// in that moment.
var homeOpened = func(home string) {}

// fixFilePerm takes write, and for a file that isn't public read, from the group and others on the regular file of
// this user's named name in dir, through a descriptor opened without following a link. A file it can't open is left
// for homeOwned to judge.
func fixFilePerm(dir *os.File, name string, public bool) error {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	f := os.NewFile(uintptr(fd), filepath.Join(dir.Name(), name))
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
