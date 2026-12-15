//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// homeOwned refuses a person home outside this user's profile folder, whose access list keeps it to the user and
// administrators, or one that is a link. Who else may write a folder is in its access list, which this doesn't read,
// so a home elsewhere is refused.
func homeOwned(home string) error {
	profile, err := windows.GetCurrentProcessToken().GetUserProfileDirectory()
	if err != nil {
		return fmt.Errorf("can't find your profile folder, where a person home belongs: %w", err)
	}
	if !insideDir(home, profile) {
		return fmt.Errorf("the person home %s isn't in your profile folder %s, whose access list keeps it to you: "+
			"name a folder there with %s", home, profile, personHomeEnv)
	}
	fi, err := os.Lstat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || fi.Mode()&os.ModeIrregular != 0 {
		return fmt.Errorf("the person home %s is a link: name the folder it points to with %s", home, personHomeEnv)
	}
	if !fi.IsDir() {
		return fmt.Errorf("the person home %s isn't a folder", home)
	}
	return nil
}

// fixHomePerms changes nothing on Windows, where the profile folder's access list keeps the home to its user.
var fixHomePerms = func(home string) error { return nil }

// homePlace is homeOwned on Windows, which checks only where the home is.
func homePlace(home string) error { return homeOwned(home) }
