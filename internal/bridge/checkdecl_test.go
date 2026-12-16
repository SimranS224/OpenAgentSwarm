package bridge

import (
	"strings"
	"testing"
	"time"
)

// erdosCheck is the declaration a Lean repository like erdos would give: its check script, the axiom checker it runs,
// the build files that pick the toolchain and the dependencies, and the step that fetches Mathlib's build and builds
// the accepted head, whose .lake each check starts with.
const erdosCheck = `# What every reviewer's bridge runs on a submission, from the repository's root.
command = ["bash", "scripts/check.sh"]
timeout = "2h"
prepare = ["bash", "-c", "lake exe cache get && lake build"]
prepare_timeout = "8h"
keep = [".lake"]
protected = [
  "scripts/**",         # the check and the axiom checker
  "lakefile.lean",
  "lake-manifest.json",
  'lean-toolchain',
]
flag = [
  'set_option\s+debug',
  "addDecl",
  "_root_",
  '^\s*example\b',
  "#eval",
  "run_cmd",
  "implemented_by",
  "extern",
  "unsafe",
  '^\s*axiom\b',
]
`

// TestACheckDeclarationParses checks that a declaration in the TOML the docs show reads as written, and that a
// pattern protects what it names, a folder's contents with it, in any case, and the declaration itself.
func TestACheckDeclarationParses(t *testing.T) {
	d, err := ParseCheckDecl([]byte(erdosCheck))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(d.Command, " ") != "bash scripts/check.sh" || d.Timeout != 2*time.Hour || len(d.Protected) != 4 ||
		len(d.Flags) != 10 || len(d.Prepare) != 3 || d.Prepare[2] != "lake exe cache get && lake build" ||
		d.PrepareTimeout != 8*time.Hour || strings.Join(d.Keep, ",") != ".lake" {
		t.Fatalf("read %+v", d)
	}
	for file, want := range map[string]bool{
		"scripts/check.sh":            true,
		"scripts/AxiomCheck.lean":     true,
		"scripts/lib/new.lean":        true, // a file the check would import, added under a protected folder
		"Scripts/Check.sh":            true, // the same file on a case-insensitive checkout
		"lakefile.lean":               true,
		"LEAN-TOOLCHAIN":              true,
		".oas/check.toml":             true, // always, though no pattern names it
		".OAS/Check.toml":             true,
		"Erdos/Problem30.lean":        false,
		"lakefile.lean.bak":           false,
		"docs/scripts/check.sh":       false,
		".oas/notes.md":               false,
		"lean-toolchain/whatever":     true, // what's in a folder a pattern names
		"scriptsx/check.sh":           false,
		"lake-manifest.json.extra":    false,
		".lake/build/lib/Erdos.olean": true, // what keep names is what the check starts with
		".lake":                       true,
		"src/.lake/x":                 false,
	} {
		if got := d.Protects(file); got != want {
			t.Errorf("Protects(%q) = %v, want %v", file, got, want)
		}
	}
	for line, want := range map[string]string{
		"set_option  debug.skipKernelTC true":   `set_option\s+debug`,
		"  example : 1 = 1 := rfl":              `^\s*example\b`,
		"theorem examples_ok : True := trivial": "",
		"axiom choice' : False":                 `^\s*axiom\b`,
		"-- no axioms here":                     "",
		"@[implemented_by fastImpl] def f":      "implemented_by",
	} {
		if got := d.Flag(line); got != want {
			t.Errorf("Flag(%q) = %q, want %q", line, got, want)
		}
	}
	plain, err := ParseCheckDecl([]byte(`command = ["make", "check"]`))
	if err != nil || plain.Timeout != DefaultCheckTimeout || plain.Protects("Makefile") || !plain.Protects(CheckFile) ||
		plain.Prepare != nil || plain.PrepareTimeout != DefaultPrepareTimeout {
		t.Fatalf("a declaration of only a command: %+v, %v", plain, err)
	}
	deep, err := ParseCheckDecl([]byte("command = [\"make\"]\nprepare = [\"make\", \"deps\"]\n" +
		`keep = [".lake", "build/**/cache"]`))
	if err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string][2]bool{
		".lake": {true, false}, ".lake/packages": {false, false}, "build": {false, true},
		"build/x/y": {false, true}, "build/x/cache": {true, true}, "src": {false, false}, ".LAKE": {false, false},
	} {
		if named, beneath := deep.keeps(rel); named != want[0] || beneath != want[1] {
			t.Errorf("keeps(%q) = %v, %v, want %v", rel, named, beneath, want)
		}
	}
	extra, err := ParseCheckDecl([]byte("command = [\"make\"]\nenv = [\"GOFLAGS\", \"JAVA_HOME\"]\n" +
		`read = [".m2/repository", ".gradle/caches/**"]`))
	if err != nil || strings.Join(extra.Env, ",") != "GOFLAGS,JAVA_HOME" || len(extra.Read) != 2 {
		t.Fatalf("env and read: %+v, %v", extra, err)
	}
	esc, err := ParseCheckDecl([]byte(`command = ["sh", "-c", "printf 'é\t\"x\"\\n'"]`))
	if err != nil || esc.Command[2] != "printf 'é\t\"x\"\\n'" {
		t.Fatalf("escapes: %q, %v", esc.Command, err)
	}
}

// TestACheckDeclarationRefusesWhatItDoesntTake checks that anything outside the declaration's small TOML is refused
// with the line it is on, so a typo can't quietly drop a protection.
func TestACheckDeclarationRefusesWhatItDoesntTake(t *testing.T) {
	for decl, want := range map[string]string{
		``:                       "command must name the program",
		`command = []`:           "command must name the program",
		`command = "make check"`: "command must be an array of strings",
		`command = ["make"]` + "\nprotect = [\"a\"]":                                               `line 2: unknown key "protect"`,
		`command = ["make"]` + "\n[check]":                                                         "line 2: tables aren't part of",
		`command = ["make"]` + "\ncommand = [\"x\"]":                                               "line 2: command is given twice",
		`command = ["make"]` + "\ntimeout = 30":                                                    `expected a string`,
		`command = ["make"]` + "\ntimeout = \"soon\"":                                              `timeout "soon" must be a duration`,
		`command = ["make"]` + "\ntimeout = \"25h\"":                                               "at most 24h0m0s",
		`command = ["make"]` + "\ntimeout = \"-1m\"":                                               "must be a duration",
		`command = ["make"]` + "\nprotected = [\"/etc\"]":                                          "from the repository's root",
		`command = ["make"]` + "\nprotected = [\"a/../b\"]":                                        "can't be empty, . or ..",
		`command = ["make"]` + "\nprotected = [\"a/\"]":                                            "from the repository's root",
		`command = ["make"]` + "\nprotected = [\"[a\"]":                                            "syntax error in pattern",
		`command = ["make"]` + "\nflag = [\"(\"]":                                                  "isn't a regular expression",
		`command = ["make"]` + "\nflag = \"sorry\"":                                                "flag must be an array of strings",
		`command = ["make"` + "\n":                                                                 "expected , or ]",
		`command = ["make] `:                                                                       "a string isn't closed",
		"command = [\"ma\nke\"]":                                                                   "a string ends at the end of its line",
		`command = ["""make"""]`:                                                                   "multi-line strings",
		`command = ["make"] extra`:                                                                 "unexpected text after command's value",
		`command = ["\q"]`:                                                                         `\q isn't an escape`,
		`command = ["\u12"]`:                                                                       `\u needs 4 hex digits`,
		`command = ["\uD800"]`:                                                                     "isn't a character",
		"command = [\"\xff\"]":                                                                     "isn't UTF-8",
		`command = ["make"]` + strings.Repeat("\n", 65<<10):                                        "over 64 KB",
		`command = ["make"]` + "\nprepare = []\nkeep = [\".lake\"]":                                "prepare must name the program",
		`command = ["make"]` + "\nprepare = \"make deps\"":                                         "prepare must be an array",
		`command = ["make"]` + "\nprepare = [\"make\"]":                                            "prepare needs keep",
		`command = ["make"]` + "\nkeep = [\".lake\"]":                                              "keep and prepare_timeout go with prepare",
		`command = ["make"]` + "\nprepare_timeout = \"1h\"":                                        "keep and prepare_timeout go with prepare",
		`command = ["make"]` + "\nprepare = [\"make\"]\nkeep = [\"/x\"]":                           "keep \"/x\"",
		`command = ["make"]` + "\nprepare = [\"make\"]\nkeep = [\"x\"]\nprepare_timeout = \"25h\"": "prepare_timeout \"25h\"",
		`command = ["make"]` + "\nenv = \"GOFLAGS\"":                                               "env must be an array",
		`command = ["make"]` + "\nenv = [\"GH_TOKEN\"]":                                            "holds a secret (TOKEN)",
		`command = ["make"]` + "\nenv = [\"npm_config_authToken\"]":                                "holds a secret (TOKEN)",
		`command = ["make"]` + "\nenv = [\"DEPLOY_KEY\"]":                                          "holds a secret (KEY)",
		`command = ["make"]` + "\nenv = [\"DB_Password\"]":                                         "holds a secret (PASSWORD)",
		`command = ["make"]` + "\nenv = [\"CLIENT_SECRET\"]":                                       "holds a secret (SECRET)",
		`command = ["make"]` + "\nenv = [\"GOOGLE_APPLICATION_CREDENTIALS\"]":                      "holds a secret (CREDENTIAL)",
		`command = ["make"]` + "\nenv = [\"aws_region\"]":                                          "no AWS_ variable",
		`command = ["make"]` + "\nenv = [\"GH_HOST\"]":                                             "no GH_ variable",
		`command = ["make"]` + "\nenv = [\"GITHUB_ACTIONS\"]":                                      "no GITHUB_ variable",
		`command = ["make"]` + "\nenv = [\"OAS_HOME\"]":                                            "no OAS_ variable",
		`command = ["make"]` + "\nenv = [\"LITELLM_BASE_URL\"]":                                    "no model endpoint",
		`command = ["make"]` + "\nenv = [\"A=B\"]":                                                 "give a variable's name",
		`command = ["make"]` + "\nread = [\"/etc\"]":                                               "from your home folder",
		`command = ["make"]` + "\nread = [\"../x\"]":                                               "from your home folder",
		`command = ["make"]` + "\nread = [\".ssh\"]":                                               "reaches ~/.ssh",
		`command = ["make"]` + "\nread = [\".config\"]":                                            "reaches ~/.config/gh",
		`command = ["make"]` + "\nread = [\".config/**\"]":                                         "reaches ~/.config/gh",
		`command = ["make"]` + "\nread = [\".*\"]":                                                 "reaches ~/.openagentswarm",
		`command = ["make"]` + "\nread = [\"**\"]":                                                 "reaches ~/.openagentswarm",
		`command = ["make"]` + "\nread = [\".Cargo/credentials.toml\"]":                            "reaches ~/.cargo/credentials.toml",
		`command = ["make"]` + "\nread = [\".aws/config\"]":                                        "reaches ~/.aws",
		`command = ["make"]` + "\nread = [\"*/hosts.yml\"]":                                        "reaches ~/.openagentswarm",
		`command = ["make"]` + "\nread = [\".m2/**\"]":                                             "reaches ~/.m2/settings.xml",
		`command = ["make"]` + "\nread = [\"tools/*/lib\"]":                                        "",
		`command = ["make"]` + "\nenv = [\"SSH_AUTH_SOCK\"]":                                       "holds a secret (AUTH)",
		`command = ["make"]` + "\nenv = [\"DATABASE_URL\"]":                                        "(DATABASE_URL) or reaches one",
		`command = ["make"]` + "\nenv = [\"SENTRY_DSN\"]":                                          "(_DSN) or reaches one",
		`command = ["make"]` + "\nenv = [\"OAUTH_CLIENT\"]":                                        "(AUTH) or reaches one",
		`command = ["make"]` + "\nenv = [\"KUBECONFIG\"]":                                          "no KUBE variable",
		`command = ["make"]` + "\nenv = [\"DOCKER_HOST\"]":                                         "no DOCKER_ variable",
		`command = ["make"]` + "\nenv = [\"GIT_AUTHOR_NAME\"]":                                     "",
		`command = ["make"]` + "\nread = [\"Library\"]":                                            "reaches ~/Library",
		`command = ["make"]` + "\nread = [\"Library/Caches\"]":                                     "reaches ~/Library",
		`command = ["make"]` + "\nread = [\"Library/Caches/*\"]":                                   "reaches ~/Library",
		`command = ["make"]` + "\nread = [\"Library/Application Support/Code\"]":                   "reaches ~/Library",
		`command = ["make"]` + "\nread = [\"Library/Caches/pip/**\"]":                              "",
		`command = ["make"]` + "\nread = [\".cache/huggingface/**\"]":                              "reaches ~/.cache/huggingface/token",
		`command = ["make"]` + "\nread = [\".cache/huggingface/hub\"]":                             "",
		`command = ["make"]` + "\nread = [\".zsh_history\"]":                                       "reaches ~/.zsh_history",
		`command = ["make"]` + "\nread = [\".pgpass\"]":                                            "reaches ~/.pgpass",
		`command = ["make"]` + "\nread = [\".gradle/**/jars\"]":                                    "** may only end a path",
	} {
		if want == "" {
			if _, err := ParseCheckDecl([]byte(decl)); err != nil {
				t.Errorf("%.60q: %v", decl, err)
			}
			continue
		}
		_, err := ParseCheckDecl([]byte(decl))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.60q: want an error containing %q, got %v", decl, want, err)
		}
	}
}

// TestACheckGetsNoSecretByAnyName checks the names a check.toml can't pass or open: passwords by their short names, an
// address that can carry a user and password, a proxy's, a webhook; the shells' startup and env files, which export
// keys, the person's own folders, and the caches of their browsers and Apple's apps. What a build needs still passes.
func TestACheckGetsNoSecretByAnyName(t *testing.T) {
	for _, name := range []string{"MYSQL_PWD", "DB_PASS", "SMTP_PASS", "GPG_PASSPHRASE_X", "SQLALCHEMY_DATABASE_URI",
		"MONGO_URI", "POSTGRES_URL", "CELERY_BROKER_URL", "SLACK_WEBHOOK_URL", "PIP_EXTRA_INDEX_URL", "HTTPS_PROXY",
		"http_proxy", "ALL_PROXY", "GOPROXY", "SENTRY_AUTH", "NPM_CONFIG__AUTH", "LITELLM_BASE_URL"} {
		if checkEnvName(name) == nil {
			t.Errorf("a check.toml may pass %s", name)
		}
	}
	for _, name := range []string{"GOFLAGS", "CGO_ENABLED", "JAVA_HOME", "GIT_AUTHOR_NAME", "PWD", "NODE_OPTIONS"} {
		if err := checkEnvName(name); err != nil {
			t.Errorf("a check.toml can't pass %s: %v", name, err)
		}
	}
	for _, p := range []string{".zshenv", ".zshrc", ".zprofile", ".bash_profile", ".bashrc", ".profile", ".envrc",
		".env", ".config/fish", ".config/fish/config.fish", ".local/share/zoxide", "Documents", "Documents/**",
		"Desktop/**", "Downloads/x", "Library/Caches/com.apple.Safari", "Library/Caches/Google", ".z*", "D*"} {
		if checkHomeRead(p) == nil {
			t.Errorf("a check.toml may read ~/%s", p)
		}
	}
	for _, p := range []string{".m2/repository", ".gradle/caches/**", "Library/Caches/pip", ".config/nvim"} {
		if err := checkHomeRead(p); err != nil {
			t.Errorf("a check.toml can't read ~/%s: %v", p, err)
		}
	}
}
