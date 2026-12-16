package main

import (
	"encoding/binary"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	attrCmnExtendedSecurity = 0x00400000
	fsoptNoFollow           = 0x1
	kauthFilesecMagic       = 0x012cc16d
	kauthACEKindMask        = 0xf
	kauthACEPermit          = 1
	// kauthWriteRights are the rights that change a file or folder or what is in it: write and add_file, delete,
	// append and add_subdirectory, delete_child, writeattr, writeextattr, writesecurity, chown, and the generic
	// all and write.
	kauthWriteRights = 1<<2 | 1<<4 | 1<<5 | 1<<6 | 1<<8 | 1<<10 | 1<<12 | 1<<13 | 1<<21 | 1<<23
)

// aclWritable refuses a file or folder whose access list allows anyone a right to change it: macOS checks such an
// entry before the mode's bits, so a mode without group or other write says nothing of it. It refuses an entry that
// names the owner too, since telling the owner's entry from another user's would take the directory service; a deny
// entry, such as the one macOS puts on a home folder, is fine. It reads the list with getattrlist, not acl_get_file,
// which needs cgo, and doesn't follow a link.
func aclWritable(p string) error {
	path, err := unix.BytePtrFromString(p)
	if err != nil {
		return err
	}
	al := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: attrCmnExtendedSecurity}
	buf := make([]byte, 8192)
	if _, _, errno := unix.Syscall6(unix.SYS_GETATTRLIST, uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&al)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), fsoptNoFollow, 0); errno != 0 {
		return fmt.Errorf("%s: reading its access list: %w", p, errno)
	}
	return aclEntries(p, buf)
}

// aclEntries reads getattrlist's answer for ATTR_CMN_EXTENDED_SECURITY: its length, then an attrreference to a
// kauth_filesec (magic, owner and group GUIDs, entry count, flags, then 24-byte entries of a GUID, flags and rights).
func aclEntries(p string, buf []byte) error {
	le := binary.LittleEndian
	total := int(le.Uint32(buf))
	if total < 4 || total > len(buf) {
		return fmt.Errorf("%s: its access list can't be read", p)
	}
	if total < 12 {
		return nil
	}
	off, n := int(int32(le.Uint32(buf[4:]))), int(le.Uint32(buf[8:]))
	if n == 0 {
		return nil
	}
	start := 4 + off
	if off < 0 || n < 44 || start+n > total {
		return fmt.Errorf("%s: its access list can't be read", p)
	}
	sec := buf[start : start+n]
	if le.Uint32(sec) != kauthFilesecMagic {
		return fmt.Errorf("%s: its access list can't be read", p)
	}
	count := le.Uint32(sec[36:])
	if count == 0xffffffff {
		return nil
	}
	if 44+int(count)*24 > n {
		return fmt.Errorf("%s: its access list can't be read", p)
	}
	for i := 0; i < int(count); i++ {
		e := sec[44+i*24:]
		if le.Uint32(e[16:])&kauthACEKindMask == kauthACEPermit && le.Uint32(e[20:])&kauthWriteRights != 0 {
			return fmt.Errorf("%s has an access list entry that lets someone change it (ls -le shows it; "+
				"chmod -N removes the list)", p)
		}
	}
	return nil
}
