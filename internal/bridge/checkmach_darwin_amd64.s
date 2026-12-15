#include "textflag.h"

// Trampolines to libSystem's Mach calls and sandbox_check (checkmach_darwin.go).

TEXT libc_task_self_trap_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_task_self_trap(SB)
GLOBL	·libc_task_self_trap_trampoline_addr(SB), RODATA, $8
DATA	·libc_task_self_trap_trampoline_addr(SB)/8, $libc_task_self_trap_trampoline<>(SB)

TEXT libc_task_set_special_port_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_task_set_special_port(SB)
GLOBL	·libc_task_set_special_port_trampoline_addr(SB), RODATA, $8
DATA	·libc_task_set_special_port_trampoline_addr(SB)/8, $libc_task_set_special_port_trampoline<>(SB)

TEXT libc_mach_ports_register_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_mach_ports_register(SB)
GLOBL	·libc_mach_ports_register_trampoline_addr(SB), RODATA, $8
DATA	·libc_mach_ports_register_trampoline_addr(SB)/8, $libc_mach_ports_register_trampoline<>(SB)

TEXT libc_sandbox_check_trampoline<>(SB),NOSPLIT,$0-0
	JMP	libc_sandbox_check(SB)
GLOBL	·libc_sandbox_check_trampoline_addr(SB), RODATA, $8
DATA	·libc_sandbox_check_trampoline_addr(SB)/8, $libc_sandbox_check_trampoline<>(SB)
