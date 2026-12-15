//go:build unix

package main

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

// safePath refuses a program oas person runs, ssh-keygen or a security-key provider, that root didn't install: with
// links resolved, the file and every folder above it are root's and writable by no one else, by mode or by an access
// list. That is OpenSSH's safe_path rule for middleware without its allowance for the user's own files, since a
// program the user copied still loads its libraries from where it came. It returns the path with links resolved,
// which is what oas person runs, so a link swapped after the check runs nothing new.
func safePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s isn't an absolute path", path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s isn't a file", real)
	}
	if err := safeEntry(real, fi, programRule); err != nil {
		return "", err
	}
	return real, safeFolders(filepath.Dir(real), programRule)
}

// folderRule is who may own the folders above a path, and how far up they are checked.
type folderRule int

const (
	// programRule is a program's: root's, every folder up to /.
	programRule folderRule = iota
	// homeRule is a person home's: root's or this user's, up to this user's home folder. A folder with the sticky
	// bit, as /tmp, may be writable by others, who can't rename or remove what is in it that isn't theirs, so the
	// folder below it, root's or this user's, stays put.
	homeRule
)

// safeFolders checks dir and each folder above it as rule says; dir has no links.
func safeFolders(dir string, rule folderRule) error {
	stop := ""
	if rule == homeRule {
		stop = passwdHome()
	}
	for p := dir; ; {
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		if err := safeEntry(p, fi, rule); err != nil {
			return err
		}
		parent := filepath.Dir(p)
		if p == stop || parent == p {
			return nil
		}
		p = parent
	}
}

// passwdHome is this user's home folder as the user database has it, links resolved, or "" when it can't be read:
// not $HOME, which whoever starts the process sets.
func passwdHome() string {
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || u.HomeDir == "" {
		return ""
	}
	h, err := filepath.EvalSymlinks(u.HomeDir)
	if err != nil {
		return ""
	}
	return h
}

func safeEntry(p string, fi os.FileInfo, rule folderRule) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%s: this system doesn't say who owns it", p)
	}
	switch {
	case st.Uid == 0:
	case rule == homeRule && int(st.Uid) == os.Getuid():
	case int(st.Uid) == os.Getuid():
		return fmt.Errorf("%s is yours, not root's: root didn't install it", p)
	default:
		return fmt.Errorf("%s belongs to another user (uid %d)", p, st.Uid)
	}
	if fi.Mode().Perm()&0o022 != 0 && !(rule == homeRule && fi.IsDir() && fi.Mode()&os.ModeSticky != 0) {
		return fmt.Errorf("%s is writable by its group or others (%v)", p, fi.Mode())
	}
	return aclWritable(p)
}
