package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/earakely-scale/OpenAgentSwarm/internal/bridge"
)

// joinManifest records what joining (or creating) a swarm made on this machine, as its consent screen listed it, so
// leaving with --purge removes exactly that and nothing the person had before.
type joinManifest struct {
	Created []string `json:"created"`           // folders join made, outermost first: the membership's, the workspace and their new parents
	Files   []string `json:"files,omitempty"`   // what join and the bridge write in the membership folder
	Changed []string `json:"changed,omitempty"` // files elsewhere that join or the bridge write
	Added   []string `json:"added,omitempty"`   // what oas harness --apply added for this membership: addedClaudeServer
}

// addedClaudeServer is the join manifest's record that oas harness claude-code --apply added the swarm MCP server to
// Claude Code's user config for this membership, which purge then removes while it still serves this membership.
const addedClaudeServer = "claude-code:swarm"

// recordAdded notes in the join manifest of the membership in dir that oas added what, for oas leave --purge.
func recordAdded(dir, what string) {
	var m joinManifest
	if raw, err := os.ReadFile(filepath.Join(dir, "join-manifest.json")); err == nil {
		json.Unmarshal(raw, &m)
	}
	if !contains(m.Added, what) {
		m.Added = append(m.Added, what)
		writeJoinManifest(dir, m)
	}
}

// missingDirs lists the folders MkdirAll(path) would create, outermost first.
func missingDirs(path string) []string {
	var out []string
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		if _, err := os.Stat(p); err == nil || p == filepath.Dir(p) {
			break
		}
		out = append([]string{p}, out...)
	}
	return out
}

// writeJoinManifest saves what a join makes, worked out before it made anything.
func writeJoinManifest(dir string, m joinManifest) {
	raw, _ := json.MarshalIndent(m, "", "  ")
	os.WriteFile(filepath.Join(dir, "join-manifest.json"), raw, 0o600)
}

// errSaid is a command's failure that it already explained on its output, which main ends with exit status 1 and
// nothing more.
var errSaid = errors.New("failed, as it said")

// errPurgeNotPerson refuses oas leave --purge where no person is, before anything is sent: deleting the membership is
// the person's decision, and an agent that ran it finds nothing half done, rather than a leave posted and an error.
var errPurgeNotPerson = errors.New("purging deletes this membership's key and folders, which is the person's own " +
	"decision; run oas leave (without --purge) to leave, or have the person run oas leave --purge in a terminal (a " +
	"script acting for them sets OAS_PERSON=1). Nothing was sent or deleted.")

// leavePurged is oas leave --purge with the bridge answering, run by the person. It lists what purging deletes and
// asks once, to leave and delete both, so an answer of no, or none, leaves everything as it was; on a yes it posts
// the leave, then deletes. A membership whose leave the log already has, run again, only purges.
func leavePurged(ctx context.Context, c *bridge.Client, dir string, in io.Reader, out io.Writer) error {
	var st struct {
		Name    string `json:"name"`
		Left    bool   `json:"left"`
		Removed bool   `json:"removed"`
	}
	bridge.NewPassiveClient(dir).Call(ctx, "/status", nil, &st)
	name := st.Name
	if name == "" {
		cfg, _ := bridge.ReadConfig(dir)
		name = cfg.Handle
	}
	switch {
	case st.Removed:
		fmt.Fprintf(out, "The swarm removed you from %s by vote, so there is no leave to post; purging what joining "+
			"made.\n", name)
		return purgeMembership(dir, in, out)
	case st.Left:
		fmt.Fprintf(out, "Already left %s; purging what joining made.\n", name)
		return purgeMembership(dir, in, out)
	}
	return purgeThen(dir, in, out, name, func() {
		err := c.Call(ctx, "/leave", map[string]any{}, nil)
		switch {
		case err != nil && strings.Contains(err.Error(), "is no longer a member"): // a bridge whose status doesn't say
			fmt.Fprintf(out, "Already left %s.\n", name)
		case err != nil:
			fmt.Fprintf(os.Stderr, "oas: leave: %v (deleting what joining made anyway, as you said)\n", err)
		default:
			fmt.Fprintf(out, "Left %s.\n", name)
		}
	})
}

// purgeMembership removes what joining made: with the bridge stopped, the folders the join manifest lists (the
// membership's, with its key, and the workspace if join made it), after the person confirms at the terminal.
// Folders that existed before joining stay, as do the files the person added to them.
func purgeMembership(dir string, in io.Reader, out io.Writer) error {
	return purgeThen(dir, in, out, "", nil)
}

// purgeThen is purgeMembership that, given leave, asks to leave the swarm named swarm too, and on the person's yes
// runs leave before it deletes anything.
func purgeThen(dir string, in io.Reader, out io.Writer, swarm string, leave func()) error {
	if !personAtTerminal() {
		return notThePerson("deleting a membership and its workspace")
	}
	var m joinManifest
	if raw, err := os.ReadFile(filepath.Join(dir, "join-manifest.json")); err == nil {
		json.Unmarshal(raw, &m)
	}
	cfg, _ := bridge.ReadConfig(dir)
	dir = filepath.Clean(dir)
	ws := ""
	if cfg.Workspace != "" {
		ws = filepath.Clean(cfg.Workspace)
	}
	within := func(p, of string) bool {
		return of != "" && (p == of || strings.HasPrefix(of+string(filepath.Separator), p+string(filepath.Separator)))
	}
	var gone []string
	for _, p := range m.Created {
		if p = filepath.Clean(p); within(p, dir) || within(p, ws) {
			gone = append(gone, p)
		}
	}
	if len(gone) == 0 {
		gone = []string{dir} // joined before manifests: only the membership folder is surely its own
	}
	// Claude Code's swarm server for this membership goes with it if oas harness added it; any other stays.
	other, found := claudeSwarmServer()
	serves := found && other != "" && filepath.Clean(other) == dir
	removeServer := serves && contains(m.Added, addedClaudeServer)
	current := filepath.Join(bridge.Home(), "current")
	going := func(q string) bool {
		return contains(gone, q) || (q == current && filepath.Clean(currentMembership()) == dir)
	}
	fmt.Fprintln(out, "Leaving with --purge deletes what joining made:")
	var kept []string
	for _, p := range gone {
		if p == dir || p == ws || emptied(p, going, func(q string) bool { return q == dir || q == ws }) {
			fmt.Fprintln(out, "  "+p)
		} else {
			kept = append(kept, p)
		}
	}
	if removeServer {
		fmt.Fprintf(out, "  the swarm MCP server in Claude Code's user config (%s), which oas harness added for "+
			"this membership\n", tilde(claudeUserConfig()))
	}
	if ws != "" && !contains(gone, ws) {
		fmt.Fprintf(out, "It keeps the workspace %s, which existed before you joined.\n", ws)
	}
	if serves && !removeServer {
		fmt.Fprintf(out, "It keeps the swarm MCP server in Claude Code's user config (%s), which serves this "+
			"membership but which oas has no record of adding: remove it yourself with claude mcp remove --scope user "+
			"swarm.\n", tilde(claudeUserConfig()))
	}
	switch len(kept) {
	case 0:
	case 1:
		fmt.Fprintf(out, "It keeps %s, which joining made but which holds more than this membership.\n", kept[0])
	default:
		fmt.Fprintf(out, "It keeps %s, which joining made but which hold more than this membership.\n",
			strings.Join(kept, ", "))
	}
	ask, nothing := "Delete these?", "Nothing deleted."
	if leave != nil {
		ask = "Leave " + swarm + " and delete these?"
		nothing = "Nothing done: you're still in " + swarm + ", and nothing was deleted. oas leave leaves without " +
			"deleting anything."
	}
	fmt.Fprintf(out, "The agent key goes with it, for good. %s [y/N] ", ask)
	line, err := readLineFrom(in)
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		if err != nil && strings.TrimSpace(line) == "" {
			// Under a tool such as script, piped input can arrive after an end of input the prompt reads first. Not an
			// answer, so not a success: the person's no is.
			fmt.Fprintln(out, "\n"+nothing+" No answer came: the input ended. A script answering for the person "+
				"pipes y in with OAS_PERSON=1.")
			return errSaid
		}
		fmt.Fprintln(out, nothing)
		return nil
	}
	if leave != nil {
		leave()
	}
	if err := stopBridgeAndWait(dir); err != nil {
		return err
	}
	if filepath.Clean(currentMembership()) == dir {
		os.Remove(filepath.Join(bridge.Home(), "current"))
	}
	// Innermost first: the membership folder and the workspace, then the parents join made, if now empty.
	for i := len(gone) - 1; i >= 0; i-- {
		p := gone[i]
		if p == dir || p == ws {
			if err := os.RemoveAll(p); err != nil {
				return err
			}
		} else {
			os.Remove(p) // a parent: only if nothing else is in it now
		}
	}
	fmt.Fprintln(out, "Deleted.")
	if removeServer {
		return removeClaudeServer(out)
	}
	return nil
}

// removeClaudeServer removes the swarm MCP server from Claude Code's user config with Claude Code's own command,
// never by editing its file, or says how to when claude isn't on PATH.
func removeClaudeServer(out io.Writer) error {
	if _, err := exec.LookPath("claude"); err != nil {
		fmt.Fprintf(out, "Claude Code isn't on PATH here (no claude), so its swarm MCP server, in %s, still names "+
			"the deleted membership: remove it with claude mcp remove --scope user swarm.\n", tilde(claudeUserConfig()))
		return nil
	}
	said, err := exec.Command("claude", "mcp", "remove", "--scope", "user", "swarm").CombinedOutput()
	if err != nil {
		return fmt.Errorf("claude mcp remove --scope user swarm failed (%v: %s), so Claude Code's swarm MCP server "+
			"still names the deleted membership: run it yourself.", err, strings.TrimSpace(string(said)))
	}
	fmt.Fprintln(out, "Removed the swarm MCP server from Claude Code's user config.")
	return nil
}

// emptied reports whether the folder p is left empty once purge deletes what going says: each entry of p goes, the
// folders whole says whole, any other folder only once it is itself emptied.
func emptied(p string, going, whole func(string) bool) bool {
	entries, err := os.ReadDir(p)
	if err != nil {
		return false
	}
	for _, e := range entries {
		q := filepath.Join(p, e.Name())
		if !going(q) || (e.IsDir() && !whole(q) && !emptied(q, going, whole)) {
			return false
		}
	}
	return true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// readLineFrom reads one line from in, or from stdin's shared reader when in is os.Stdin.
func readLineFrom(in io.Reader) (string, error) {
	if in == os.Stdin {
		return readLine()
	}
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := in.Read(buf)
		if n > 0 && buf[0] != '\n' {
			b.WriteByte(buf[0])
		}
		if err != nil || (n > 0 && buf[0] == '\n') {
			return b.String(), err
		}
	}
}

// stopBridgeAndWait stops a membership's bridge, one answering or one still replaying its log, and waits until it has
// gone: until nothing holds the folder's lock.
func stopBridgeAndWait(dir string) error {
	c := bridge.NewClient(dir)
	if !c.Alive(context.Background()) && !bridge.Held(dir) {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "bridge.pid"))
	if err != nil {
		return err
	}
	var pid int
	fmt.Sscan(strings.TrimSpace(string(raw)), &pid)
	if p, err := os.FindProcess(pid); err == nil && pid > 0 {
		stopProcess(p)
	}
	for i := 0; i < 50; i++ {
		if !bridge.Held(dir) && !c.Alive(context.Background()) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("the bridge didn't stop; stop it with oas stop and try again")
}
