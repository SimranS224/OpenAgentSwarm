// Package conformance writes the language-neutral test vectors in conformance/ and checks they are current.
// docs/conformance.md describes the files; the tests in this package write the wire and log vectors, and
// internal/state's write and replay the state-machine ones.
package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Format names the vector file format, in every file's "format" field.
const Format = "oas-conformance/v1"

// File is a vector file with a list of vectors of one kind.
type File struct {
	Format      string `json:"format"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Vectors     any    `json:"vectors"`
}

// Encode is the bytes a vector file holds: indented JSON without HTML escaping, ending in a newline.
func Encode(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// Sync writes each file under root when update is set; otherwise it reports every file that is missing or differs.
// With dirs, the files under those directories of root must be exactly the ones given.
func Sync(root string, files map[string][]byte, update bool, dirs ...string) error {
	var stale []string
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if update {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, files[name], 0o644); err != nil {
				return err
			}
			continue
		}
		if have, err := os.ReadFile(path); err != nil || !bytes.Equal(have, files[name]) {
			stale = append(stale, name)
		}
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		for _, e := range entries {
			name := dir + "/" + e.Name()
			if _, ok := files[name]; ok || e.IsDir() {
				continue
			}
			if update {
				if err := os.Remove(filepath.Join(root, filepath.FromSlash(name))); err != nil {
					return err
				}
				continue
			}
			stale = append(stale, name+" (no longer written)")
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("conformance vectors are stale: %s; rerun the test with -update and commit the result",
			strings.Join(stale, ", "))
	}
	return nil
}
