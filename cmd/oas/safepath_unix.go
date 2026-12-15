//go:build unix

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// safePath refuses a program oas person runs, ssh-keygen or a security-key provider, that a user other than root and
// this one could swap, as OpenSSH's safe_path refuses a provider: with links resolved, the file and each folder above
// it, up to this user's home, is owned by root or this user and writable by neither its group nor others. It returns
// the path with links resolved, which is what oas person runs, so a link swapped after the check runs nothing new.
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
	if err := safeEntry(real, fi, false); err != nil {
		return "", err
	}
	return real, safeFolders(filepath.Dir(real), false)
}

// safeFolders checks dir and each folder above it, up to this user's home, as safePath checks them; dir has no links.
// With sticky, a folder with the sticky bit, as /tmp, may be writable by others, who can't rename or remove what is
// in it that isn't theirs, so the folder below it, root's or this user's, stays put.
func safeFolders(dir string, sticky bool) error {
	home := ""
	if h, err := os.UserHomeDir(); err == nil {
		home, _ = filepath.EvalSymlinks(h)
	}
	for p := dir; ; {
		fi, err := os.Stat(p)
		if err != nil {
			return err
		}
		if err := safeEntry(p, fi, sticky); err != nil {
			return err
		}
		parent := filepath.Dir(p)
		if p == home || parent == p {
			return nil
		}
		p = parent
	}
}

func safeEntry(p string, fi os.FileInfo, sticky bool) error {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%s: this system doesn't say who owns it", p)
	}
	if st.Uid != 0 && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%s belongs to another user (uid %d)", p, st.Uid)
	}
	if fi.Mode().Perm()&0o022 != 0 && !(sticky && fi.IsDir() && fi.Mode()&os.ModeSticky != 0) {
		return fmt.Errorf("%s is writable by its group or others (%v)", p, fi.Mode())
	}
	return nil
}
