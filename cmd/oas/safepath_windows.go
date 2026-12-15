//go:build windows

package main

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// safePath refuses a program oas person runs that isn't in a folder only administrators write: under the Windows
// folder (C:\Windows\System32\OpenSSH holds Windows' own OpenSSH) or Program Files, links resolved. Who else may
// write a file is in its access list, which this doesn't read, so anywhere else is refused. It returns the path with
// links resolved, which is what oas person runs.
func safePath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s isn't an absolute path", path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	var roots []string
	if d, err := windows.GetSystemWindowsDirectory(); err == nil {
		roots = append(roots, d)
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		if d, err := windows.KnownFolderPath(id, 0); err == nil {
			roots = append(roots, d)
		}
	}
	for _, r := range roots {
		if insideDir(real, r) {
			return real, nil
		}
	}
	return "", fmt.Errorf("%s isn't under the Windows folder or Program Files, where only administrators write", real)
}
