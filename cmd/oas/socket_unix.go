//go:build unix

package main

import (
	"fmt"
	"os"
	"syscall"
)

// socketMine refuses a bridge's socket that isn't a socket of this user's: a bridge another user runs is theirs to
// answer as they like.
func socketMine(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%s isn't a socket", path)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("the bridge's socket %s isn't yours, so oas person doesn't ask it", path)
	}
	return nil
}
