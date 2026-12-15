package bridge

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// keptEnv are the variables whose values the bridge leaves in its starting environment: what the system's libraries
// look up, none of it a secret.
var keptEnv = []string{"HOME", "LANG", "LOGNAME", "PATH", "SHELL", "TERM", "TMPDIR", "TZ", "USER",
	"__CF_USER_TEXT_ENCODING"}

var hiddenEnv struct {
	sync.Once
	err error
}

// hideStartingEnvironment blanks the values of the environment the bridge was started with, but keptEnv's and the
// LC_ ones, in the copy the kernel keeps at the top of its stack. Any program of the person's reads that copy by
// KERN_PROCARGS2, as ps -E does, and Seatbelt doesn't gate it, so a check could read the bridge's keys there. Go
// keeps its own copy, which os.Getenv and the programs the bridge starts use.
func hideStartingEnvironment() error {
	hiddenEnv.Do(func() { hiddenEnv.err = blankStartingEnvironment() })
	return hiddenEnv.err
}

func blankStartingEnvironment() error {
	top, err := unix.SysctlUint64("kern.usrstack64")
	if err != nil {
		return err
	}
	args, err := unix.SysctlRaw("kern.procargs2", os.Getpid())
	if err != nil {
		return err
	}
	if len(args) < 4 {
		return errors.New("its arguments read short")
	}
	argc, strs := int(binary.NativeEndian.Uint32(args)), args[4:]
	// The kernel reads strs from the top of the stack down, so they end where the stack does.
	start := uintptr(top) - uintptr(len(strs))
	mem := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&start))), len(strs))
	if !bytes.Equal(mem, strs) {
		return errors.New("its starting environment isn't where the kernel says")
	}
	// The executable's path, the padding after it, the arguments, then the environment up to an empty string.
	next := func(i int) int {
		if j := bytes.IndexByte(strs[i:], 0); j >= 0 {
			return i + j + 1
		}
		return len(strs)
	}
	i := next(0)
	for i < len(strs) && strs[i] == 0 {
		i++
	}
	for n := 0; n < argc && i < len(strs); n++ {
		i = next(i)
	}
	for i < len(strs) && strs[i] != 0 {
		end := next(i) - 1
		kv := string(strs[i:end])
		if name, _, ok := strings.Cut(kv, "="); ok && !slices.Contains(keptEnv, name) && !strings.HasPrefix(name, "LC_") {
			clear(mem[i+len(name)+1 : end])
		}
		i = end + 1
	}
	return nil
}
