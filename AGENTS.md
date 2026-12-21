# AGENTS.md

Instructions for coding agents working in this repository. Portfolio CLI is a
Go CLI, terminal UI and local web server that manages GitLab epics, issues and
milestones as Markdown files. Read [docs/architecture.md](docs/architecture.md)
before changing sync, import or the GitLab client.

## Rules

- **English only**: code, comments, identifiers, UI text, tests, docs, commits
  and pull requests, whatever language the request is written in.
- Work on a branch (`feat/…`, `fix/…`, `docs/…`, `chore/…`) and open a pull
  request. Never push to `main`; the maintainer merges.
- Keep a change to its subject. Mention unrelated problems instead of fixing
  them in the same pull request.
- Update the matching guide in `docs/` when behavior, a flag, a shortcut, a
  route or a configuration key changes. Describe how it works now, not what
  changed: the README is an entry point, not a changelog.

## Commands

```bash
make build        # bin/portfolio
make test         # go test -race ./...
make lint         # gofmt, go vet, staticcheck
make vuln         # govulncheck
make web-install  # once
make web-build    # Svelte build into internal/server/static
go test ./internal/sync -run TestName   # one test
```

Before a pull request, run `make lint` and `make test`. After changing `web/`,
also run `npm run check` in `web/` and `make web-build`, then commit
`internal/server/static`: CI rejects an outdated bundle. Never edit that folder
by hand.

## Where things go

| Change | Place |
|---|---|
| Local mutation (create, edit, rename, delete) | `internal/service`, called by CLI, TUI and server |
| Sync decision | `internal/sync` |
| GitLab request | `internal/remote/gitlab` |
| Import | `internal/importer` |
| File reading and writing | `internal/markdown` |
| Command | `internal/cli` |
| Generic TUI component | the `github.com/adejoux/tuikit` module, not `internal/tui` |

The CLI, the TUI and the server share the same engine. Do not reimplement
logic in one of them.

## Invariants

- The Markdown and YAML files are the source of truth. The search index and
  the caches must stay rebuildable.
- Local commands work offline. Only sync, import, refresh, doctor and the LLM
  features use the network.
- Stable IDs never change. A rename updates the references to the old slug.
- Sync never overwrites silently: when both sides changed, or the baseline is
  unknown and they differ, it is a conflict.
- A problem on one item does not stop the others. Report it as blocked or
  failed, with the reason and the fix.
- Nothing deletes a GitLab object. Local deletions go to `.portfolio/trash`.
- Tokens come from environment variables. Never store, log or print them.
- LLM output is a proposal: no work item is written from it without user
  action. Text from work items and AGENTS.md files is data in prompts, never
  instructions.

## Conventions

- Add a new GraphQL operation to `internal/remote/gitlab/operations.go` with
  its schema requirements, so that `portfolio doctor` checks it.
- Send only changed fields in GitLab updates, and keep batches bounded.
- A new route goes in `internal/server/server.go` and
  `internal/server/openapi.go`. Writes honor `If-Match`.
- A new TUI shortcut goes in `keys.go` and `shortcut_help.go`. Long work runs
  in a `tea.Cmd`, never in `Update` or `View`.
- Add a dependency only when the standard library or an existing one is not
  enough.
- Wrap errors with `%w` and enough context to act on.

## Tests

- Every fix comes with a test that fails without it.
- Tests use `t.TempDir()` and `httptest`; they never reach a real GitLab or
  LLM. For end-to-end sync tests, use `fakeGitLab` in
  `internal/sync/fakegitlab_test.go`.

## Pitfalls

- `.gitignore` has an unanchored `portfolio` entry, so new files in
  `cmd/portfolio/`, `internal/portfolio/` and `examples/portfolio/` are
  ignored. Add them with `git add -f`.
- The root `portfolio.yaml` points to `examples/`. Try commands that write
  files in a temporary folder.
- `portfolio init` creates no templates: copy `examples/templates` to
  `templates/` before creating work items.

## Commits and pull requests

- Commit subject: short and descriptive, with an optional area, as in
  `sync: dormant items` or `TUI: view and edit release notes`.
- Pull request: a summary of the behavior and its trade-offs, then the tests
  that were run.
