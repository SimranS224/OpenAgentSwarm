package main

import (
	"strings"
	"testing"
)

func TestUnknownCommandSuggestsTheClosest(t *testing.T) {
	for typo, want := range map[string]string{"statu": `"status"`, "porpose": `"propose"`, "jion": `"join"`,
		"inbx": `"inbox"`} {
		if err := unknownCommand(typo); !strings.Contains(err.Error(), "did you mean "+want) {
			t.Errorf("%s: %v", typo, err)
		}
	}
	if err := unknownCommand("xyzzy"); strings.Contains(err.Error(), "did you mean") {
		t.Errorf("a command near nothing got a suggestion: %v", err)
	}
	for c := range memberCommands {
		for _, o := range otherCommands {
			if c == o {
				t.Errorf("%s is both a member command and one of main's", c)
			}
		}
	}
}
