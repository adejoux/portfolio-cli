# Architecture

For contributors. The repository rules are in [AGENTS.md](../AGENTS.md).

```text
CLI ─┐
TUI ─┼─ service ── Markdown repositories (source of truth)
Web ─┘     │
           ├─ sync / importer ── remote/gitlab ── GitLab
           └─ search (SQLite FTS5, rebuildable)
```

## Packages

| Package | Role |
|---|---|
| `cmd/portfolio` | Entry point |
| `internal/cli` | Cobra commands |
| `internal/tui`, `tuilog` | Bubble Tea UI, built on `github.com/adejoux/tuikit`, and its log |
| `internal/server` | HTTP API, event stream, embedded web UI |
| `internal/service` | Local mutations and the server's read model |
| `internal/domain` | Work item, milestone and project types; no dependencies |
| `internal/config` | `portfolio.yaml` |
| `internal/markdown`, `fsutil` | File repositories and file helpers |
| `internal/sync` | Three-way sync, baselines, tracked collections, `PortfolioIndex` |
| `internal/importer` | GitLab and file imports |
| `internal/bulk` | Excel workbook for creating many epics |
| `internal/remote/gitlab` | GitLab GraphQL and REST client |
| `internal/doctor` | Diagnostics |
| `internal/llm`, `authoring`, `releasenotes` | LLM client, drafting, release notes |
| `internal/template`, `render`, `portfolio` | Templates, Markdown report, hierarchy |
| `internal/search`, `completion`, `usercache` | Search index, form completion, GitLab user names |
| `web` | Svelte 5 UI, built into `internal/server/static` |

## Sync decisions

- **Baselines hold both checksums**, local and GitLab, plus GitLab's
  `updatedAt`. That is what tells an edit on one side from a conflict.
- **Reads have two phases**: a light summary, then details for changed items
  only. Batches are bounded by item count and query size, and split again when
  GitLab rejects a query as too large or too complex.
- **Updates are patches**: only changed fields are sent. A null parent or
  milestone is sent only to clear an existing one.
- **The response of a mutation becomes the baseline**, without another read.
- **Status is set after creation.** Some GitLab versions refuse it in
  `workItemCreate`. The name of its input field also varies (`status`,
  `statusId`, `name`), so it is found by introspection.
- **Descriptions are normalized** (line endings, trailing newlines) before
  they are compared.
- **Labels, users and statuses are cached for one apply only**, so the next
  one sees changes made in GitLab.
- **Collection members are identified by project path and IID**, because the
  REST and GraphQL APIs return different IDs for the same issue.

## GitLab client

GraphQL operations are registered in `internal/remote/gitlab/operations.go`
with their schema requirements. The client and `doctor` share this registry.

Work items are read and written with GraphQL. The issue import browser uses
the REST group issues endpoint, because `group.workItems` does not list the
issues of every project; group projects also come from REST.

All requests go through one send function, which writes the debug traces.

## Web UI

`npm run build` writes to `internal/server/static`, embedded with `go:embed`.
The result is committed so that `go install` works without Node; CI fails when
it is out of date.
