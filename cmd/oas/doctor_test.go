package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

func TestDoctorOnAStoppedBridge(t *testing.T) {
	dir := t.TempDir()
	if err := bridge.WriteConfig(dir, bridge.Config{Agent: "amber", SwarmURL: "http://127.0.0.1:1/s/kit",
		Harness: "codex-that-isnt-installed"}); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range doctor(dir) {
		got[c.Name] = c.Status
	}
	if got["bridge"] != "fail" || got["host"] != "fail" || got["harness"] != "ok" {
		t.Fatalf("a stopped bridge on an unreachable host: %v", got)
	}
	os.Remove(filepath.Join(dir, "config.json"))
	if cs := doctor(dir); len(cs) != 1 || cs[0].Status != "fail" {
		t.Fatalf("a folder without its config: %+v", cs)
	}
}

func TestAlarmSeverity(t *testing.T) {
	for alarm, want := range map[string]string{
		"FORK: the host signed size 3 with another root":         "fail",
		"CENSORED: the host left out alice's msg.post":           "fail",
		"UPGRADE: entry 9: this swarm runs newer rules":          "fail",
		"STANDBY s keeps no copy of this swarm":                  "warn",
		"UNWITNESSED: the host has published checkpoints past 3": "warn",
		"EXIT: this membership now follows s":                    "ok",
	} {
		if got := alarmSeverity(alarm); got != want {
			t.Errorf("%q: %s, want %s", alarm, got, want)
		}
	}
}
