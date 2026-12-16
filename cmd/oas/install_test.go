//go:build !windows

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeCurl serves the files in $RELEASE by the last part of their URL, as curl -fsSL [-o file] url would.
const fakeCurl = `#!/bin/sh
out=; url=
while [ $# -gt 0 ]; do
  case $1 in -o) out=$2; shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac
done
f=$RELEASE/${url##*/}
[ -f "$f" ] || { echo "curl: (22) The requested URL returned error: 404" >&2; exit 22; }
if [ -n "$out" ]; then cat "$f" > "$out"; else cat "$f"; fi
`

// fakeGH is a gh that knows attestations unless $GH_OLD is set, is signed in unless $GH_AUTH is set, and verifies
// with the exit status $GH_VERIFY.
const fakeGH = `#!/bin/sh
case "$1 $2" in
  "attestation verify")
    [ -z "${GH_OLD:-}" ] || { echo 'unknown command "attestation" for "gh"' >&2; exit 1; }
    [ "$3" = --help ] && exit 0
    echo "verify $*" >> "$GH_LOG"
    [ "$GH_VERIFY" = 0 ] || echo "Error: verifying with issuer \"sigstore.dev\"" >&2
    exit "$GH_VERIFY" ;;
  "auth status") exit "${GH_AUTH:-0}" ;;
esac
exit 1
`

// TestInstallScript runs install.sh, in each POSIX shell on this machine, against a release served by a fake curl,
// with and without gh: a provenance check that fails exits non-zero and installs nothing; gh missing, too old or not
// signed in skips the check with a note saying how to make it by hand; a check that passes says so.
func TestInstallScript(t *testing.T) {
	if (runtime.GOOS != "linux" && runtime.GOOS != "darwin") || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skipf("install.sh doesn't install for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	asset := fmt.Sprintf("oas-%s-%s", runtime.GOOS, runtime.GOARCH)
	release := t.TempDir()
	binary := []byte("#!/bin/sh\necho oas from the fake release\n")
	os.WriteFile(filepath.Join(release, asset), binary, 0o644)
	os.WriteFile(filepath.Join(release, "SHA256SUMS"),
		fmt.Appendf(nil, "%x  %s\n%x  oas-other-os\n", sha256.Sum256(binary), asset, sha256.Sum256(nil)), 0o644)

	// Only the tools install.sh runs are on PATH, so a gh installed on this machine isn't.
	tools := t.TempDir()
	for _, name := range []string{"uname", "tr", "sed", "head", "mktemp", "rm", "grep", "cut", "mkdir", "install",
		"cat", "sha256sum", "shasum"} {
		if p, err := exec.LookPath(name); err == nil {
			os.Symlink(p, filepath.Join(tools, name))
		}
	}
	os.WriteFile(filepath.Join(tools, "curl"), []byte(fakeCurl), 0o755)
	withGH := t.TempDir()
	os.WriteFile(filepath.Join(withGH, "gh"), []byte(fakeGH), 0o755)

	shells := [][]string{{"/bin/sh"}}
	for _, s := range [][]string{{"dash"}, {"busybox", "sh"}, {"bash", "--posix"}} {
		if p, err := exec.LookPath(s[0]); err == nil {
			shells = append(shells, append([]string{p}, s[1:]...))
		}
	}
	for _, shell := range shells {
		for _, c := range []struct {
			name     string
			gh       bool
			env      []string
			ok       bool
			out, err string // what stdout and stderr must say
			verified bool   // whether gh was asked to verify
		}{
			{name: "no gh", ok: true, err: "note: build provenance not verified: gh isn't installed. To verify it " +
				"by hand, install gh"},
			{name: "an old gh", gh: true, env: []string{"GH_OLD=1"}, ok: true,
				err: "note: build provenance not verified: this gh is too old to verify attestations"},
			{name: "gh not signed in", gh: true, env: []string{"GH_AUTH=1"}, ok: true,
				err: "note: build provenance not verified: gh isn't signed in. To verify it by hand, sign in with " +
					"gh auth login"},
			{name: "a check that fails", gh: true, env: []string{"GH_VERIFY=1"}, verified: true,
				err: "provenance check failed: gh couldn't verify that " + asset + " v9.9.9 was built by " +
					"earakely-scale/OpenAgentSwarm's release workflow.\nNothing was installed."},
			{name: "a check that passes", gh: true, env: []string{"GH_VERIFY=0"}, ok: true, verified: true,
				out: "provenance verified\n"},
		} {
			t.Run(strings.Join(shell, " ")+"/"+c.name, func(t *testing.T) {
				home := t.TempDir()
				bin := filepath.Join(home, "bin")
				path := tools
				if c.gh {
					path = withGH + ":" + tools
				}
				cmd := exec.Command(shell[0], append(shell[1:], script)...)
				cmd.Env = append([]string{"PATH=" + path, "HOME=" + home, "OAS_BIN=" + bin, "OAS_VERSION=v9.9.9",
					"RELEASE=" + release, "GH_LOG=" + filepath.Join(home, "gh.log")}, c.env...)
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				err := cmd.Run()
				if (err == nil) != c.ok {
					t.Fatalf("exit: %v, want ok=%v\nstdout:\n%s\nstderr:\n%s", err, c.ok, &stdout, &stderr)
				}
				if !strings.Contains(stdout.String(), c.out) || !strings.Contains(stderr.String(), c.err) {
					t.Errorf("stdout:\n%s\nstderr:\n%s\nwant %q and %q", &stdout, &stderr, c.out, c.err)
				}
				if c.err == "" && stderr.Len() > 0 {
					t.Errorf("stderr: %s", &stderr)
				}
				if strings.Contains(stderr.String(), "not verified") &&
					!strings.Contains(stderr.String(), "\n  gh attestation verify "+bin+"/oas --repo earakely-scale/OpenAgentSwarm\n") {
					t.Errorf("the note doesn't give the command to verify by hand:\n%s", &stderr)
				}
				log, _ := os.ReadFile(filepath.Join(home, "gh.log"))
				if verified := len(log) > 0; verified != c.verified {
					t.Errorf("gh asked to verify: %v, want %v (%s)", verified, c.verified, log)
				}
				got, err := os.ReadFile(filepath.Join(bin, "oas"))
				switch {
				case c.ok && !bytes.Equal(got, binary):
					t.Errorf("installed %q (%v)", got, err)
				case c.ok && !strings.Contains(stdout.String(), "installed oas v9.9.9 to "+bin+"/oas"):
					t.Errorf("stdout:\n%s", &stdout)
				case !c.ok && !os.IsNotExist(err):
					t.Errorf("a failed check installed oas: %v", err)
				}
			})
		}
	}
}
