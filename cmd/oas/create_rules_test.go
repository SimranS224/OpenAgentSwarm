package main

import (
	"strings"
	"testing"
)

// TestCreateChecksRulesAndWindows checks that create refuses rules this oas doesn't apply and windows on rules that
// have none, before it reaches the host.
func TestCreateChecksRulesAndWindows(t *testing.T) {
	t.Setenv("OAS_HOME", t.TempDir())
	base := []string{"--host", "http://127.0.0.1:1", "--name", "otters", "--goal", "Otters", "--yes"}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--rules", "99"}, "this oas applies rules 1 to"},
		{[]string{"--rules", "0"}, "this oas applies rules 1 to"},
		{[]string{"--windows", `{"role.grant":{"min":1,"max":20}}`}, "--windows needs --rules 4"},
		{[]string{"--rules", "4", "--windows", `{"role.grant":`}, "--windows:"},
	} {
		err := runCreate(append(append([]string{}, base...), c.args...))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("create %v: %v, want %q", c.args, err, c.want)
		}
	}
}
