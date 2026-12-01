package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/standby"
)

// TestStandbyInfo prints a standby's report: one block per swarm with its host, how far its copy trails the host's
// checkpoint, when it last caught up and cosigned, and what it is stuck on; JSON for scripts; and a warning when the
// standby stopped writing it.
func TestStandbyInfo(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	r := standby.Report{Name: "team-standby", URL: "http://standby.example:8092", At: now.Add(-3 * time.Second),
		Swarms: []standby.Kept{
			{Swarm: "oas1otters", Name: "otters", Handle: "otters", Host: "https://swarms.example", Entries: 1520,
				HostCheckpoint: 1520, CaughtUpAt: now.Add(-time.Second), Cosigned: 1520,
				CosignedAt: now.Add(-12 * time.Second)},
			{Swarm: "oas1seals", Name: "seals", Handle: "seals-2", Host: "https://other.example", Entries: 1480,
				HostCheckpoint: 1520, Behind: 40, CaughtUpAt: now.Add(-6 * time.Minute), Cosigned: 1470,
				CosignedAt: now.Add(-7 * time.Minute), MissingFiles: 2, Failed: "sha256:ab: 503 Service Unavailable",
				CheckError: "dial tcp: connection refused",
				Alarms:     []string{"2026-11-30T11:50:00Z FORK: the host signed size 9\x1b[2J with another root"}},
			{Swarm: "oas1newts", Host: "https://new.example", Entries: 2,
				Frozen: "rules v4 unknown: state checked to entry 1, so this standby cosigns nothing past it"},
		}}
	dir := t.TempDir()
	raw, _ := json.Marshal(r)
	if err := os.WriteFile(filepath.Join(dir, standby.ReportFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := standbyKeeps(&b, dir, false, now); err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", b.String())
	for _, want := range []string{
		"team-standby at http://standby.example:8092 keeps 3 swarms (as of 3s ago)",
		"otters  oas1otters\n  host      https://swarms.example\n  entries   1520, the host's checkpoint 1520: caught up\n" +
			"  cosigned  1520, 12s ago\n",
		"seals (/s/seals-2)  oas1seals",
		"entries   1480, the host's checkpoint 1520: 40 behind, last caught up 6m ago",
		"cosigned  1470, 7m ago",
		"files     2 missing; the last fetch failed: sha256:ab: 503 Service Unavailable",
		"error     checking the host's checkpoint: dial tcp: connection refused",
		"ALARM     2026-11-30T11:50:00Z FORK: the host signed size 9?[2J with another root",
		"(not read yet)  oas1newts", "entries   2; no checkpoint from the host yet", "cosigned  nothing yet",
		"rules     rules v4 unknown: state checked to entry 1, so this standby cosigns nothing past it",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(b.String(), "running?") {
		t.Error("a fresh report was called stale")
	}
	b.Reset()
	if err := standbyKeeps(&b, dir, false, now.Add(10*time.Minute)); err != nil ||
		!strings.Contains(b.String(), "is oas standby serve running") {
		t.Errorf("a report ten minutes old: %v\n%s", err, b.String())
	}
	b.Reset()
	var back standby.Report
	if err := standbyKeeps(&b, dir, true, now); err != nil || json.Unmarshal(b.Bytes(), &back) != nil ||
		len(back.Swarms) != 3 || back.Swarms[1].Behind != 40 || back.Swarms[1].Host != "https://other.example" {
		t.Errorf("--json: %v\n%s", err, b.String())
	}
	if err := standbyKeeps(&b, t.TempDir(), false, now); err == nil || !strings.Contains(err.Error(), "oas standby serve") {
		t.Errorf("a folder without a report: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/standby/v1/info" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"name":"team-standby","url":"http://standby.example:8092","key":"did:key:z6Mk",` +
			`"vkey":"team-standby+0a1b2c3d+AQ","swarms":["oas1otters","oas1seals"]}`))
	}))
	defer srv.Close()
	b.Reset()
	if err := standbyAbout(&b, srv.URL+"/", false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"team-standby at http://standby.example:8092", "vkey  team-standby+0a1b2c3d+AQ",
		"keeps 2 swarms", "oas1seals", "oas standby info --dir"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("about: missing %q in\n%s", want, b.String())
		}
	}
}
