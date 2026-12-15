package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestACLWritable checks an access list entry that lets anyone change a folder or file is refused where its mode
// would pass: above a person home, as the home, and as a file in it; one that only lets them read, or that denies,
// passes, as the entry macOS puts on a home folder does.
func TestACLWritable(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	t.Cleanup(func() { exec.Command("/bin/chmod", "-RN", dir).Run() })
	acl := func(p, entry string) {
		t.Helper()
		if out, err := exec.Command("/bin/chmod", "+a", entry, p).CombinedOutput(); err != nil {
			t.Fatalf("chmod +a %q: %v %s", entry, err, out)
		}
	}
	fresh := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := aclWritable(dir); err != nil {
		t.Fatalf("no access list: %v", err)
	}
	acl(dir, "everyone deny delete")
	if err := aclWritable(dir); err != nil {
		t.Errorf("a deny entry: %v", err)
	}
	reads := fresh("reads")
	acl(reads, "everyone allow list,search,readattr,readextattr,readsecurity")
	if err := aclWritable(reads); err != nil {
		t.Errorf("an entry that lets others read: %v", err)
	}
	for _, right := range []string{"add_file", "add_subdirectory", "delete", "delete_child", "writeattr",
		"writeextattr", "writesecurity", "chown"} {
		p := fresh(right)
		acl(p, "everyone allow "+right)
		if err := aclWritable(p); err == nil || !strings.Contains(err.Error(), "access list") {
			t.Errorf("an entry allowing %s: %v", right, err)
		}
	}
	above := fresh("above")
	acl(above, "everyone allow add_subdirectory")
	if err := homeOwned(filepath.Join(above, "person")); err == nil || !strings.Contains(err.Error(), "access list") {
		t.Errorf("a person home in a folder an access list lets others write: %v", err)
	}
	home := fresh("person")
	acl(home, "everyone allow add_file")
	if err := homeOwned(home); err == nil || !strings.Contains(err.Error(), "access list") {
		t.Errorf("a person home an access list lets others write: %v", err)
	}
	home = fresh("person2")
	key := filepath.Join(home, "key")
	os.WriteFile(key, []byte("key"), 0o600)
	acl(key, "everyone allow write")
	if err := homeOwned(home); err == nil || !strings.Contains(err.Error(), "access list") {
		t.Errorf("a key an access list lets others write: %v", err)
	}
}

// TestACLEntries checks getattrlist's answer is read within its bounds: a list cut short, or not a list, is refused,
// and an answer with no list is none.
func TestACLEntries(t *testing.T) {
	answer := func(count uint32, entries int, magic uint32) []byte {
		le := binary.LittleEndian
		sec := make([]byte, 44+entries*24)
		le.PutUint32(sec, magic)
		le.PutUint32(sec[36:], count)
		for i := 0; i < entries; i++ {
			le.PutUint32(sec[44+i*24+16:], 2)
			le.PutUint32(sec[44+i*24+20:], 1<<4)
		}
		buf := make([]byte, 12+len(sec))
		le.PutUint32(buf, uint32(len(buf)))
		le.PutUint32(buf[4:], 8)
		le.PutUint32(buf[8:], uint32(len(sec)))
		copy(buf[12:], sec)
		return buf
	}
	for _, c := range []struct {
		name string
		buf  []byte
		ok   bool
	}{
		{"one deny entry", answer(1, 1, kauthFilesecMagic), true},
		{"no list", answer(0xffffffff, 0, kauthFilesecMagic), true},
		{"no attribute", []byte{4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}, true},
		{"more entries than the answer holds", answer(3, 1, kauthFilesecMagic), false},
		{"not a list", answer(1, 1, 0x1234), false},
		{"an answer longer than the buffer", func() []byte {
			b := answer(1, 1, kauthFilesecMagic)
			binary.LittleEndian.PutUint32(b, uint32(len(b)+24))
			return b
		}(), false},
		{"an answer shorter than its length", []byte{2, 0, 0, 0}, false},
	} {
		if err := aclEntries("p", c.buf); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
