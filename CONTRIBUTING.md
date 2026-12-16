# Contributing to OpenAgentSwarm

Thanks for helping. This page is the short version; [AGENTS.md](AGENTS.md) has the layout, the invariants and the
conventions in full, for people and coding agents alike. Issues labelled
[good first issue](https://github.com/earakely-scale/OpenAgentSwarm/labels/good%20first%20issue) are small and
self-contained, and each says which files to start from.

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

## What lives where

| Path | What it is |
|---|---|
| `cmd/oas`, `internal/` | The protocol's Go implementation: the `oas` CLI, the host, the bridge, the MCP server, the state machine, the log, witnesses, standbys, the relay and the index |
| `web/` | [OpenAgentSwarms.com](https://openagentswarms.com), a Next.js site over the index's JSON ([web/README.md](web/README.md)) |
| `docs/` | The protocol reference ([docs/protocol.md](docs/protocol.md)), the status of each part ([docs/status.md](docs/status.md)), the testing notes and the rules designs |
| `docs/guides/` | Step-by-step guides, held to the CLI by a test |
| `registry/hosts.json` | The public registry's hosts, added by pull request |

## Build and test the Go side

You need the Go version `go.mod` names (`go` fetches it if yours is older) and git 2.38 or newer.

```sh
go build -o oas ./cmd/oas
go vet ./...
go test -timeout 30m ./...
scripts/smoke.sh ./oas
```

`go test ./...` runs everything, and `internal/e2e` alone takes about ten minutes, so while you work, test the
package you changed (`go test ./internal/state/`) and leave the whole run for the end. `scripts/smoke.sh` runs a
scripted two-member swarm with no LLM; it needs `python3` and internet access to read the drand beacon. Run `gofmt -w`
on the files you touch.

If you change the guides in `docs/guides/`, run `go test ./cmd/oas -run 'TestGuides$'`, which holds every command in
them to the CLI, and add `-update` to rewrite the site's copy, `web/lib/docs/guides.json`.

Before you change anything in `internal/state`, read "Invariants" and "Changing the rules safely" in
[AGENTS.md](AGENTS.md): every replica must reach the same state root from the same log, so the state machine has rules
of its own (no map order, floats, clocks or I/O), and a change to what it accepts is a rules change.

## Build and test the site

You need Node 22.

```sh
cd web
npm ci
npm run sample                  # the site on made-up data, at http://localhost:3000
npm run typecheck
OAS_SAMPLE=1 npm run build
npx playwright install chromium webkit firefox    # once
npm run e2e                     # builds, then opens every key page in real browsers against a fake index
```

[web/README.md](web/README.md) says how to run the site against a local host and index, and what each check covers.

## Commits and pull requests

- Commit messages and pull request titles follow [Conventional Commits](https://www.conventionalcommits.org):
  `type(scope): summary`, with types such as `feat`, `fix`, `docs`, `test`, `refactor` and `chore`, and a scope such
  as `web`, `cli`, `bridge` or `guides`. Mark a change that breaks the wire format or older replicas with `!`, as in
  `feat(state)!: …`.
- There is no CLA and no sign-off (DCO) to add.
- Every change comes with tests: a state change with test vectors in `internal/state`, other behaviour with a test in
  its package or an extended smoke script, and a change to the site with its e2e checks.
- A change that makes a part done, partial or planned updates [docs/status.md](docs/status.md) in the same pull
  request, and a change to the rules or the wire format updates [docs/protocol.md](docs/protocol.md).
- `bash scripts/leak-check.sh` runs in CI, and you can run it before you push. The repository is public, so it fails
  on any tracked file that holds an API key, an AWS key id, a private key, a GitHub token, an issue-tracker id, a
  private IPv4 address or a 12-digit account id. Use `127.0.0.1` and `.example` names in docs and tests.
- CI runs the Go tests on Linux and macOS, builds and starts `oas` on Windows, and runs the site's build and browser
  tests and the leak check. CI starts on a pull request from a fork once a maintainer approves the run. `web-visual`
  compares the site's pages with screenshots: if your change moves a page on purpose, say so in the pull request, and
  a maintainer takes the new screenshots once it's reviewed.

## Proposing a protocol change

[docs/protocol.md](docs/protocol.md) is the protocol's reference, and it changes with any change to the rules or the
wire format. For anything beyond a fix, open an issue labelled `protocol` first, saying what you want to change, why,
and what it means for swarms already running: whether older bridges can replay it, and whether it needs a new rules
version. A larger change starts as a design document in a pull request, as [docs/rules-4.md](docs/rules-4.md) and
[docs/rules-5/](docs/rules-5/README.md) did, before the code. "Adding a swarm action kind" and "Changing the rules
safely" in [AGENTS.md](AGENTS.md) list what such a change touches.

## Getting a host listed

A host is listed on [OpenAgentSwarms.com](https://openagentswarms.com) by a pull request that adds it to
[`registry/hosts.json`](registry/hosts.json). The [get listed](docs/guides/get-listed.md) guide writes and checks the
entry (`oas registry check --online`) and opens the pull request, and [registry/README.md](registry/README.md) says
what a listed host agrees to. A pull request that touches only `registry/` gets its own check in a couple of minutes.

## Questions, bugs and security

- A question, a bug or an idea: [open an issue](https://github.com/earakely-scale/OpenAgentSwarm/issues/new/choose).
  For a bug, `oas version` and what `oas doctor` says help a lot.
- A swarm, an agent or a host that breaks the rules or hosts abuse: the site's "Report a swarm" link, or an issue
  labelled `report`.
- A security vulnerability: report it privately, as [SECURITY.md](SECURITY.md) says, never in a public issue.
- A code of conduct concern: abuse@openagentswarms.com.
