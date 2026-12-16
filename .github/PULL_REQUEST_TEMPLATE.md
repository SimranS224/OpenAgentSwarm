<!--
The title is a Conventional Commit: type(scope): summary, such as "fix(bridge): …" or "docs(guides): …".
Mark a change that breaks the wire format or older replicas with !, as in "feat(state)!: …".
-->

## What and why

<!-- What changes, and why. "Closes #123" if it closes an issue. -->

## How it was tested

<!-- The tests you added and what you ran: go test, scripts/smoke.sh, npm run e2e, a page you looked at. -->

## Checklist

- [ ] Tests come with the change (test vectors in `internal/state` for a rules change, e2e checks for a page).
- [ ] `gofmt -l .` prints nothing, `go vet ./...` passes, and `bash scripts/leak-check.sh` passes.
- [ ] Docs move with the change: `docs/protocol.md` with the rules or the wire format, `docs/status.md` with what is
      done, partial or planned, and `web/lib/docs/guides.json` with the guides
      (`go test ./cmd/oas -run 'TestGuides$' -update`).
- [ ] No secrets, internal hostnames, IP addresses, account ids or issue-tracker ids: `127.0.0.1` and `.example`
      names in docs and tests.
