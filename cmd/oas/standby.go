package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/standby"
)

// reportStale is how old a standby's report may be before info asks whether the standby is running; it writes one
// every few seconds.
const reportStale = time.Minute

// standbyKeeps prints what the standby whose folder is dir keeps, from the report it writes there.
func standbyKeeps(w io.Writer, dir string, asJSON bool, now time.Time) error {
	r, err := standby.ReadReport(dir)
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	writeReport(w, r, now)
	return nil
}

// writeReport writes a standby's report for a person: a few lines per swarm, saying how far its copy trails the host.
func writeReport(w io.Writer, r standby.Report, now time.Time) {
	fmt.Fprintf(w, "%s at %s keeps %s (as of %s)\n", r.Name, r.URL, plural(len(r.Swarms), "swarm"), ago(now, r.At))
	if now.Sub(r.At) > reportStale {
		fmt.Fprintln(w, "It hasn't written a report since: is oas standby serve running on this folder?")
	}
	for _, k := range r.Swarms {
		name := clean(k.Name)
		if name == "" {
			name = "(not read yet)"
		}
		if k.Handle != "" && k.Handle != k.Name {
			name += " (/s/" + clean(k.Handle) + ")"
		}
		fmt.Fprintf(w, "\n%s  %s\n", name, k.Swarm)
		host := k.Host
		if k.Hosting {
			host += " (this standby took the swarm over and hosts it now)"
		}
		fmt.Fprintf(w, "  host      %s\n", host)
		switch {
		case k.HostCheckpoint == 0:
			fmt.Fprintf(w, "  entries   %d; no checkpoint from the host yet\n", k.Entries)
		case k.Behind == 0:
			fmt.Fprintf(w, "  entries   %d, the host's checkpoint %d: caught up\n", k.Entries, k.HostCheckpoint)
		default:
			last := "not caught up since the standby started"
			if !k.CaughtUpAt.IsZero() {
				last = "last caught up " + ago(now, k.CaughtUpAt)
			}
			fmt.Fprintf(w, "  entries   %d, the host's checkpoint %d: %d behind, %s\n", k.Entries, k.HostCheckpoint,
				k.Behind, last)
		}
		if k.Frozen != "" {
			fmt.Fprintf(w, "  rules     %s\n", oneLine(k.Frozen))
		}
		if k.Cosigned > 0 {
			fmt.Fprintf(w, "  cosigned  %d, %s\n", k.Cosigned, ago(now, k.CosignedAt))
		} else {
			fmt.Fprintln(w, "  cosigned  nothing yet")
		}
		if k.MissingFiles > 0 || k.Failed != "" {
			files := fmt.Sprintf("%d missing", k.MissingFiles)
			if k.Failed != "" {
				files += "; the last fetch failed: " + oneLine(k.Failed)
			}
			fmt.Fprintf(w, "  files     %s\n", files)
		}
		if k.CheckError != "" {
			fmt.Fprintf(w, "  error     checking the host's checkpoint: %s\n", oneLine(k.CheckError))
		}
		for _, a := range k.Alarms {
			fmt.Fprintf(w, "  ALARM     %s\n", oneLine(a))
		}
	}
}

// standbyAbout prints what the standby at url says about itself: what a policy names it by, and the swarms it keeps.
func standbyAbout(w io.Writer, url string, asJSON bool) error {
	var info standby.Info
	if err := getJSON(strings.TrimSuffix(url, "/")+"/standby/v1/info", &info); err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(info)
	}
	fmt.Fprintf(w, "%s at %s\n  key   %s\n  vkey  %s\n", clean(info.Name), clean(info.URL), clean(info.Key),
		clean(info.VKey))
	fmt.Fprintf(w, "  keeps %s\n", plural(len(info.Swarms), "swarm"))
	for _, id := range info.Swarms {
		fmt.Fprintf(w, "        %s\n", clean(id))
	}
	fmt.Fprintln(w, "On the standby's machine, oas standby info --dir <its folder> says how far behind each copy is.")
	return nil
}

// ago says how long before now t was, roughly.
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero():
		return "never"
	case d < time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
}

// oneLine keeps a message on one line and safe to print at a terminal.
func oneLine(s string) string {
	return strings.Join(strings.Fields(clean(s)), " ")
}
