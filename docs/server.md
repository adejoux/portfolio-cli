# Server

`portfolio server` serves the same files as the CLI and the TUI through a web
UI and an HTTP API.

```bash
portfolio server --open
portfolio server --remote gitlab-main --listen 127.0.0.1:9000
portfolio server --no-ui   # API only
```

Files changed outside the server are detected every 750 ms
(`--poll-interval`) and open browsers refresh.

## Security

The server listens on `127.0.0.1:8080`. Any non-loopback address requires a
bearer token:

```bash
export PORTFOLIO_SERVER_TOKEN='...'
portfolio server --listen 0.0.0.0:8080 --token-env PORTFOLIO_SERVER_TOKEN
```

Every `/api/` request then needs the token; static UI files stay public. The
UI asks for it once and keeps it in `sessionStorage`. The server speaks plain
HTTP, so put it behind a TLS proxy on an untrusted network.

Unsafe cross-origin requests are rejected (`403`) and request bodies must be
`application/json`. On a loopback address, only requests addressed to
`localhost`, `*.localhost` or a loopback IP are answered (`421` otherwise),
which blocks DNS rebinding.

## Web UI

| View | Contents |
|---|---|
| Portfolio | Graph of hierarchy and dependencies |
| Board | Issues of one milestone by status, with drag and drop |
| Visualize | Squads, QAP, Tree, Roadmap and Matrix |
| Issues, Epics | Sortable tables with searchable filters |
| Projects, Milestones | Definitions, dates and progress |

- **Create** and **Edit** write the local files only, including a drag on the
  board. GitLab changes when you apply a sync.
- **Sync plan** shows the differences. Each conflict needs an explicit choice,
  *Keep local* or *Take GitLab*, before you can apply. *Recalculate* discards
  the choices.
- **Import GitLab** browses issues, epics, projects and milestones. Items
  already imported are locked unless you enable *Refresh imported*.
- If a file changed since you opened the form, saving is refused so that the
  newer version is not overwritten.

Raw HTML in descriptions is escaped, never executed.

## HTTP API

`GET /openapi.json` describes the API. All other routes are under `/api/v1`.

| Routes | Purpose |
|---|---|
| `GET /health`, `/portfolio`, `/graph`, `/visualizations`, `/completions`, `/remotes` | Read models |
| `GET`, `POST` `/{issues,epics,projects,milestones}` | List, create |
| `GET`, `PATCH`, `DELETE` `/{issues,epics,projects,milestones}/{id}` | Read, edit, delete |
| `GET /milestones-view`, `/milestones/{id}/view` | Milestones with progress and items |
| `GET`, `POST` `/milestones/{id}/release-notes`, `POST …/publish` | [Release notes](release-notes.md) |
| `GET /search?q=` | Filters: `kind`, `project`, `state`, `limit`, `literal` |
| `POST /sync/plan`, `/sync/apply` | Synchronization |
| `GET /remotes/{remote}/{issues,epics,projects,milestones,statuses}` | Browse GitLab |
| `POST /import/{issues,epics,projects,milestones}` | Import |
| `GET /operations`, `/operations/{id}` | Background operations |
| `GET /events` | Server-sent events |
| `GET /llm/status`, `/llm/context`, `POST /llm/draft` | [LLM assistant](llm.md) |

Deleting a project or a milestone that is still used returns `409`.

### Concurrent edits

Responses carry the portfolio revision in `ETag` and `X-Portfolio-Revision`.
Send it back in `If-Match` to have a write refused with `409` if anything
changed in the meantime:

```bash
curl -X PATCH http://127.0.0.1:8080/api/v1/issues/iss_oauth \
  -H 'Content-Type: application/json' \
  -H 'If-Match: "12"' \
  -d '{"status": "In progress", "labels": ["backend", "oauth"]}'
```

### Sync and imports

`/sync/apply` and `/import/*` return `202` with an operation ID. Follow it with
`GET /operations/{id}` or on the event stream. The 200 most recent operations
are kept in memory.

```bash
curl -X POST http://127.0.0.1:8080/api/v1/sync/apply \
  -H 'Content-Type: application/json' \
  -H 'If-Match: "12"' \
  -d '{
    "remote": "gitlab-main",
    "conflictPolicy": "fail",
    "conflictOverrides": {"iss_foo": "local", "epc_bar": "remote"},
    "itemIds": ["iss_foo", "epc_bar"]
  }'

curl -X POST http://127.0.0.1:8080/api/v1/import/issues \
  -H 'Content-Type: application/json' \
  -d '{
    "remote": "gitlab-main",
    "update": true,
    "items": [{"project": "api", "iid": "42"}]
  }'
```

Project and milestone imports also accept `importIssues` (default `true`),
`refreshIssues` (`true`) and `includeClosedIssues` (`false`).

### Events

`portfolio.changed` follows every change and carries the new revision. More
precise events (`issue.updated`, `epic.created`, …) and `operation.queued`,
`.started`, `.progress`, `.completed` and `.failed` are sent as well.
