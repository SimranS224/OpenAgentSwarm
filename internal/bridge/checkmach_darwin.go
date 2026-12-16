package bridge

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// A binary that links the bridge, given machlessArg first, drops its Mach bootstrap port and runs the rest of its
// arguments (machless), before main.
func init() {
	if len(os.Args) > 2 && os.Args[1] == machlessArg {
		machless(os.Args[2:])
	}
}

// machless runs argv with no Mach bootstrap port, its task's and its registered ports both cleared, so that nothing
// it starts reaches launchd or a service launchd names: not launchctl, cfprefsd, the pasteboard, LaunchServices or
// the keychain, whatever its Seatbelt profile allows. Every Mach lookup fails, opendirectoryd's too, so libc's
// getpwuid finds no user. It is how a check starts on macOS (seatbelt), the bootstrap port being inherited by every
// process a check starts.
func machless(argv []string) {
	task, _, _ := syscall_syscall(libc_task_self_trap_trampoline_addr, 0, 0, 0)
	const taskBootstrapPort = 4
	if kr, _, _ := syscall_syscall(libc_task_set_special_port_trampoline_addr, task, taskBootstrapPort, 0); kr != 0 {
		fmt.Fprintf(os.Stderr, "oas: can't drop the bootstrap port: task_set_special_port: %d\n", int32(kr))
		os.Exit(126)
	}
	if kr, _, _ := syscall_syscall(libc_mach_ports_register_trampoline_addr, task, 0, 0); kr != 0 {
		fmt.Fprintf(os.Stderr, "oas: can't drop the registered ports: mach_ports_register: %d\n", int32(kr))
		os.Exit(126)
	}
	err := syscall.Exec(argv[0], argv, os.Environ())
	fmt.Fprintf(os.Stderr, "oas: can't run %s: %v\n", argv[0], err)
	os.Exit(126)
}

// sandboxCheck asks Seatbelt whether process pid may do op on the file at path, an existing one: 0 if it may, 1 if
// not or there is no such file, -1 if it can't say; with no op, whether pid runs sandboxed (1) or not (0). It asks
// without the kernel logging a refusal.
func sandboxCheck(pid int, op, path string) int {
	const filterPath, noReport = 1, 0x40000000
	var opp, pathp *byte
	var filter uintptr
	if op != "" {
		var err error
		if opp, err = syscall.BytePtrFromString(op); err != nil {
			return -1
		}
		if pathp, err = syscall.BytePtrFromString(path); err != nil {
			return -1
		}
		filter = filterPath | noReport
	}
	// sandbox_check's path is variadic, which arm64 macOS passes on the stack: syscall6 puts its fourth argument
	// there as well as in its register, as openat's mode needs.
	r, _, _ := syscall_syscall6(libc_sandbox_check_trampoline_addr, uintptr(pid), uintptr(unsafe.Pointer(opp)), filter,
		uintptr(unsafe.Pointer(pathp)), 0, 0)
	runtime.KeepAlive(opp)
	runtime.KeepAlive(pathp)
	return int(int32(r))
}

// The Mach calls and sandbox_check come from libSystem, as golang.org/x/sys/unix calls it without cgo.

//go:cgo_import_dynamic libc_task_self_trap task_self_trap "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_task_set_special_port task_set_special_port "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_mach_ports_register mach_ports_register "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_sandbox_check sandbox_check "/usr/lib/libSystem.B.dylib"

var (
	libc_task_self_trap_trampoline_addr        uintptr
	libc_task_set_special_port_trampoline_addr uintptr
	libc_mach_ports_register_trampoline_addr   uintptr
	libc_sandbox_check_trampoline_addr         uintptr
)

//go:linkname syscall_syscall syscall.syscall
func syscall_syscall(fn, a1, a2, a3 uintptr) (r1, r2 uintptr, err syscall.Errno)

//go:linkname syscall_syscall6 syscall.syscall6
func syscall_syscall6(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)
