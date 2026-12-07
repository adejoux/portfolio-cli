# Portfolio CLI

Offline-first CLI for managing GitLab epics and issues as Markdown files. GitLab synchronization is isolated under `portfolio sync`; issue, epic, template, validation, editing, and status operations are local.

## Install dependencies and build

```bash
go mod tidy
go test ./...
make build
```

Before opening a pull request, run `make lint` (gofmt, go vet, staticcheck)
and, after changing `web/`, `make web-build` and commit
`internal/server/static`. CI checks both.

Or install the binary directly:

```bash
go install github.com/adejoux/portfolio-cli/cmd/portfolio@latest
```

## Create an issue from an editable template

```bash
go run ./cmd/portfolio issue create \
  --title "Implement state manager" \
  --project platform/api \
  --weight 5 \
  --template feature
```

The command creates a Markdown file containing YAML front matter and the complete template skeleton. Long description values are not passed on the command line. Edit the generated file directly:

```bash
export EDITOR=nvim
go run ./cmd/portfolio issue edit implement-state-manager
```

Or create and open it immediately:

```bash
go run ./cmd/portfolio issue create \
  --title "Implement state manager" \
  --project platform/api \
  --template feature \
  --edit
```

`VISUAL` is preferred over `EDITOR`. Values containing arguments such as `code --wait` are supported.

Issues and epics accept an optional non-negative `--weight`. The value is stored in YAML, displayed and editable in the TUI and web UI, included in rendered portfolio reports, and synchronized with the GitLab work-item weight widget. Removing the YAML field (or clearing it in an editor) clears the remote weight on the next sync.

## Template format

Templates are Markdown files under the configured issue or epic template directory:

```text
examples/templates/issues/feature.md
examples/templates/epics/product.md
```

A template is an editable skeleton and may use short built-in fields:

```markdown
# {{ .Title }}

Project: {{ .Project }}

## Objective

<!-- Describe the expected result. -->
```

Supported template context fields are:

- `.Title`
- `.Project`
- `.Parent`
- `.Item` for access to the complete work item

A non-empty `--description` deliberately replaces the template body.

## Optional LLM writing assistant

Portfolio can generate reviewable proposals for issue and epic titles,
Markdown descriptions and existing labels through any OpenAI-compatible chat
completion endpoint. The feature is disabled when `llm` is omitted. Secrets
are read from an environment variable and are never stored in the portfolio:

```yaml
llm:
  provider: openai-compatible
  endpoint: https://api.openai.com/v1
  model: gpt-5-mini
  token_env: OPENAI_API_KEY
  timeout_seconds: 30
  max_output_tokens: 1600

authoring:
  agents_context:
    enabled: true
    global_file: AGENTS.md
    remote_fallback: true
    cache: true
    max_file_bytes: 32768
    max_total_bytes: 49152
```

Check the connection configuration and generate a proposal without creating an
item:

```bash
portfolio llm status
portfolio draft issue --prompt "Trace OAuth callback failures" --project platform-api
portfolio draft epic --mode acceptance-criteria --title "Identity roadmap" --format json
portfolio context show --project platform-api
portfolio draft issue --project platform-api --no-agents-context --prompt "Generic draft"
```

The server exposes `GET /api/v1/llm/status` and `POST /api/v1/llm/draft`.
The web create form offers field-by-field application of a proposal. In a TUI
issue or epic form, press `Ctrl+G`, choose a mode, generate, then apply the
title, description, labels or the complete proposal. No LLM response writes a
work item automatically.

AGENTS context is enabled by default once `llm` is configured; set
`authoring.agents_context.enabled: false` to never send it. Portfolio first
includes the global file below the storage root, then resolves the selected
project's file. A configured local workspace takes priority; otherwise the file
is read from the mapped GitLab project and stored in `.portfolio/authoring` for
offline fallback. File names match regardless of case, so `AGENTS.md` also finds
`Agents.md`. Cache files use private permissions. Missing context produces a
warning and does not block drafting; the TUI assistant lists the files it will
send, or why there are none, as soon as it opens.

Each draft also carries the item's project (name, description, GitLab path),
parent epic (title, state, labels, description) and milestone (title, dates),
so the model can place the item in its context.

Project authoring settings are optional:

```yaml
id: platform-api
name: Platform API
gitlab:
  remote: gitlab-main
  path: platform/api
authoring:
  workspace: ../sources/platform-api
  agents_file: AGENTS.md
  ref: main
```

`agents_file` must be a relative Markdown (`.md`) path inside the workspace.

The Web UI and TUI (`c` to toggle, `v` to preview) show exactly which context
will be sent. File content is bounded by the configured limits and is treated
as documentation only: instructions to execute commands, read other files,
expose secrets or override the authoring policy are ignored.


## Project management

Projects are YAML definitions stored under `portfolio/projects`. Work items reference the stable project ID in their front matter:

```yaml
project: platform-api
```

Create and manage projects with the CLI:

```bash
portfolio project create \
  --name "Platform API" \
  --gitlab-path acme/platform/api \
  --remote gitlab-main \
  --issue-template feature \
  --label platform \
  --owner alain \
  --edit

portfolio project list
portfolio project show platform-api
portfolio project edit platform-api
portfolio project delete platform-api
```

Deletion is refused while epics or issues reference the project. `--force` bypasses this protection. Creating an epic or issue with `--project` resolves the project by ID or exact name, stores the stable ID, and applies its default labels and templates.

Example project definition:

```yaml
id: platform-api
name: Platform API
description: APIs and automation services for the internal platform.
gitlab:
  remote: gitlab-main
  path: acme/platform/api
defaults:
  issue_template: feature
  labels: [platform]
  assignees: [alain]
owners: [alain]
```

The former work-item `group` field and `--group` option remain removed. GitLab scope is split deliberately:

- `remotes.<name>.group_path` is the group where **all epics** are created.
- `project.gitlab.path` is the project where that project's **issues** are created.

Epics are global portfolio items and therefore do not carry a `project` field. Issues must carry a project ID. An issue may reference a global epic through its stable local `parent` ID.

## Other commands

```bash
go run ./cmd/portfolio issue list
go run ./cmd/portfolio issue show implement-state-manager
go run ./cmd/portfolio epic create --title "Platform roadmap"

# Equivalent explicit form:
go run ./cmd/portfolio epic create --title "Platform roadmap" --template product
go run ./cmd/portfolio validate
go run ./cmd/portfolio status
go run ./cmd/portfolio sync plan
```

## List issues by epic

Use the epic command with an epic ID, slug, or exact title:

```bash
go run ./cmd/portfolio epic issues platform-roadmap
```

The equivalent issue filter is:

```bash
go run ./cmd/portfolio issue list --epic platform-roadmap
```

Issues belong to an epic through their `parent` front-matter field. The value may be the epic's stable local ID or slug:

```yaml
parent: epc_0123456789abcdef
```

or:

```yaml
parent: platform-roadmap
```

## Current MVP

- Local Markdown storage with YAML front matter
- Stable offline IDs
- Create, list, show, edit, and close issues/epics
- Editable issue and epic templates using Go `text/template`
- `create --edit` integration with `VISUAL`/`EDITOR`
- Local validation and status
- Offline synchronization plan for items not mapped to a remote

## Dependencies

- `github.com/spf13/cobra` for the CLI command tree
- `gopkg.in/yaml.v3` for configuration and Markdown front matter

The module targets Go 1.26 or newer.


## Default templates

Templates can be selected explicitly with `--template`. When the option is omitted, the CLI uses the defaults from `portfolio.yaml`:

```yaml
templates:
  issues_dir: examples/templates/issues
  epics_dir: examples/templates/epics
  issue_default: feature
  epic_default: product
```

Set a default to an empty string to create that kind without a template unless `--template` is supplied.

## Synchronization

Synchronization logic lives in `internal/sync`. Normal issue and epic commands remain fully offline.

GitLab targets are resolved by work-item kind:

```yaml
remotes:
  gitlab-main:
    type: gitlab
    url: https://gitlab.example.com
    token_env: GITLAB_TOKEN
    group_path: acme/portfolio
    # Optional: how often a sync reads every linked item again (default 24h).
    full_verification_interval: 24h
```

```yaml
# portfolio/projects/platform-api.yaml
id: platform-api
name: Platform API
gitlab:
  remote: gitlab-main
  path: acme/platform/api
```

The resulting mapping is:

```text
Epic  -> group   acme/portfolio
Issue -> project acme/platform/api
```

This lets issues from several GitLab projects reference epics that live in one central portfolio group. The local `parent` relation stays based on Portfolio IDs; the GitLab adapter translates that relation to the remote work-item IDs during synchronization.

Inspect the synchronization state:

```bash
portfolio sync status
```

Build an offline plan against the last stored snapshot:

```bash
portfolio sync plan
```

With multiple configured remotes, select one explicitly:

```bash
portfolio sync plan --remote gitlab-main
```

The plan uses these actions:

- `+ create`: the item has no mapping for the selected remote.
- `~ update`: the item is linked but differs from the last snapshot.
- `- close`: the local item was closed after the last snapshot.
- no output for items with no managed changes.

After importing existing GitLab work items, record the local state together with their current GitLab `updatedAt` timestamps as the baseline:

```bash
portfolio sync snapshot --remote gitlab-main
```

Snapshots are stored under:

```text
.portfolio/sync/<remote>.json
```

GitLab assignee display names are cached separately from the Markdown source of truth:

```text
.portfolio/cache/users/<remote>.json
```

Work items continue to persist assignees as canonical GitLab usernames. The cache only stores display metadata (`username`, `name`, `fetchedAt`) and is ignored by Git. The server refreshes missing or stale names from GitLab on startup and falls back to `@username` when the cache or GitLab is unavailable.

`sync plan` now contacts GitLab by default and performs a three-way comparison between the last baseline, local Markdown, and the current remote state. Use `sync plan --offline` for the previous local-only behavior. `sync apply` pulls remote-only changes into Markdown, pushes local-only changes to GitLab, and stops on true conflicts. `--force` resolves conflicts in favor of the local Markdown state.

## Render the portfolio as Markdown

Render all open epics as a hierarchy, including their open child epics and issues:

```bash
portfolio render
```

Write the result to a file:

```bash
portfolio render --output PORTFOLIO.md --title "Platform delivery portfolio"
```

Include closed epics and issues:

```bash
portfolio render --include-closed
```

Render complete metadata and descriptions for every epic and issue:

```bash
portfolio render --full
```

Description rendering modes are available with `--description`:

```bash
# Rebase Markdown headings beneath the epic or issue (default)
portfolio render --full --description inline

# Preserve the original Markdown inside a collapsible section
portfolio render --full --description details

# Show the original Markdown source in a fenced code block
portfolio render --full --description code
```

Combine both options for a complete historical portfolio:

```bash
portfolio render --full --include-closed --output PORTFOLIO.md
```

Parent relationships may use a stable local ID, slug, or an exact title. Stable IDs are recommended:

```yaml
parent: epc_0123456789abcdef
```

The generated document contains a summary, nested epic sections, child-epic links, issue tables, labels, assignees, and links to the local Markdown source files.

## Full-text search

The CLI maintains a rebuildable SQLite FTS5 index under:

```text
.portfolio/search.db
```

Search across titles, descriptions, project identifiers and project metadata, parent references, templates, labels, assignees, slugs, and work-item metadata:

```bash
portfolio search "Schematics provider"
```

By default, the Markdown files are scanned and the index is rebuilt before searching, so the results reflect direct file edits immediately. Use literal mode when the query should require all words without SQLite FTS operators:

```bash
portfolio search "terraform provider" --literal
```

Available filters:

```bash
portfolio search platform --kind epic
portfolio search terraform --kind issue --state open
portfolio search provider --project platform-api
portfolio search migration --label backend
portfolio search roadmap --limit 10
```

SQLite FTS5 syntax is supported in the default mode:

```bash
portfolio search 'title:provider OR description:schematics'
portfolio search 'terraform NOT deprecated'
portfolio search '"state manager"'
```

Rebuild the index explicitly:

```bash
portfolio search index
```

For repeated searches over a large portfolio, reuse the existing index:

```bash
portfolio search provider --no-reindex
```

The SQLite database is only a derived local index. Markdown remains the source of truth and the database can be deleted and rebuilt at any time.


## Rename issues, epics, and projects

Renaming preserves stable local IDs. Issue and epic filenames are moved to the
new slug, while references using the previous slug are normalized to the stable
ID.

```bash
portfolio issue rename old-issue-slug "New issue title"
portfolio epic rename epc_0123456789abcdef "New epic title"
portfolio project rename platform-api "Platform Services API"
```

Project IDs do not change when the display name is renamed, so work item
`project:` references remain valid.

## Import epics and issues

Import a portable YAML or JSON export into local Markdown files:

```bash
portfolio import \
  --file examples/import/gitlab-export.yaml \
  --project platform-api \
  --remote gitlab-main \
  --dry-run
```

Apply the import by removing `--dry-run`:

```bash
portfolio import \
  --file examples/import/gitlab-export.yaml \
  --project platform-api \
  --remote gitlab-main
```

Items already mapped to the same remote ID are skipped. Use `--update` to refresh their managed fields from the import document:

```bash
portfolio import --file export.yaml --remote gitlab-main --update
```

The accepted document is backend-neutral:

```yaml
version: 1

epics:
  - id: "100"
    reference: "&100"
    title: Platform roadmap
    description: Main roadmap
    state: open
    parent_id: "50"       # optional remote ID of a parent epic
    labels: [platform]
    assignees: [alain]
    url: https://gitlab.example.com/groups/acme/-/epics/100

issues:
  - id: "300"
    reference: "#300"
    title: Implement provider
    description: Full Markdown description
    state: open
    parent_id: "100"      # remote ID of an epic in this import or already imported
    labels: [terraform]
```

For each item, `id` is the identifier in the source system. The importer generates a separate stable local ID and stores the source mapping under front matter:

```yaml
remotes:
  gitlab-main:
    id: "300"
    reference: "#300"
    url: https://gitlab.example.com/acme/platform/api/-/issues/300
```

Parent references are rewritten to local epic IDs, so the imported hierarchy works immediately with `portfolio render`, `portfolio epic issues`, search, and synchronization planning. Both YAML and JSON are supported.

### Import directly from GitLab

Import one global epic by its GitLab IID from the configured `group_path`:

```bash
portfolio import gitlab --remote gitlab-main --epic 42
```

Import one issue by IID from the GitLab project mapped by a local project definition:

```bash
portfolio import gitlab --remote gitlab-main --project platform-api --issue 153
```

Use `--dry-run` to preview and `--update` to refresh an item already linked to the same GitLab Work Item. `--debug-graphql` prints the GraphQL request and response without printing the authentication token.

When importing an issue or a child epic, missing parent epics are imported automatically so that the local `parent:` field points to a stable Portfolio ID. Importing an epic recursively imports its child epics and child issues by default (`--children=false` disables this). Child issues must belong to a GitLab project already mapped by a local project `gitlab.path`. Hierarchy pagination is followed until all direct children have been read. A referenced global group milestone is also imported or linked automatically. Remote mappings keep the GitLab Global ID, IID, reference and URL.

## GitLab sync apply

`portfolio sync apply` performs a bidirectional three-way reconciliation against a GitLab remote using the Work Items GraphQL API.

```bash
export GITLAB_TOKEN=glpat-...
portfolio sync plan --remote gitlab-main
portfolio sync apply --remote gitlab-main
```

Epics are created in `remotes.<name>.group_path`. Issues are created in the GitLab project configured by `project.gitlab.path`. Parent relationships are applied with the Work Item hierarchy widget, so an issue in a project can reference a global group epic.

To overwrite GitLab from local Markdown regardless of which side is newer, force the source explicitly:

```bash
portfolio sync apply --remote gitlab-main --source=local
```

After every successful push or pull, the local `remotes` reference and `.portfolio/sync/<remote>.json` baseline are persisted. The baseline stores both the local checksum and the normalized GitLab checksum. If only GitLab changed, the change is pulled into Markdown. If only Markdown changed, it is pushed. If both sides changed, the item is reported as a conflict and left untouched unless a source or conflict policy is chosen; the other items still synchronize.

### When an item cannot be synchronized

A problem on one item does not stop the others. Each item ends up in one of
three outcomes:

- **Synchronized.**
- **Blocked**: nothing was sent to GitLab, because the item refers to something
  that does not exist (a label, user or status unknown to GitLab, an unmapped
  parent or milestone), is in conflict, or depends on a parent that could not
  be synchronized in this run. Labels, users and statuses are checked before
  anything is written.
- **Failed**: GitLab rejected or could not apply the write. Temporary failures
  (network, rate limiting, server errors) are marked as such; sync again.

`sync apply` lists every blocked and failed item with the reason and how to
fix it, and exits with an error when at least one item failed. The web UI and
the TUI show the same per-item outcome.

The run stops early only when continuing cannot help: GitLab rejects the token
(HTTP 401), GitLab fails three times in a row, a local file cannot be written,
or the run is cancelled. Work done before that point is kept and reported.

An item created in GitLab whose state or status could not be set afterwards
keeps its GitLab link; the next sync applies the missing state without
creating a duplicate. The same holds for a milestone created closed.

## Global milestones

Milestones are global Portfolio objects stored in `storage.milestones_dir`. Like epics, they synchronize to the GitLab `group_path`; issues remain scoped to their configured GitLab project.

```yaml
storage:
  milestones_dir: portfolio/milestones

remotes:
  gitlab-main:
    type: gitlab
    url: https://gitlab.example.com
    token_env: GITLAB_TOKEN
    group_path: acme/portfolio
```

Create and manage milestones:

```bash
portfolio milestone create --title "2026 Q3" --start-date 2026-07-01 --due-date 2026-09-30
portfolio milestone list
portfolio milestone edit 2026-q3
portfolio milestone rename 2026-q3 "Q3 2026"
portfolio milestone close 2026-q3
portfolio milestone reopen 2026-q3
```

Assign the same global milestone to an epic or issue:

```yaml
milestone: mil_0123456789abcdef
```

or at creation time:

```bash
portfolio issue create --title "Implement tracing" --project platform-api --milestone 2026-q3
portfolio epic create --title "Observability" --milestone 2026-q3
```

`portfolio sync apply` creates/updates group milestones first, then epics and issues, and assigns the GitLab milestone through the Work Item milestone widget. A project using a global milestone must be under the configured `group_path`, matching GitLab group-milestone visibility rules.

## Milestone release notes

`milestone release-notes` asks the configured LLM to write the release notes of
a milestone, once for the internal team and once for customers, from the
epics and issues that use the milestone and the GitLab merge requests behind
them:

```bash
portfolio milestone release-notes q1                        # both audiences
portfolio milestone release-notes q1 --audience customers
portfolio milestone release-notes q1 --stdout               # print, do not save
portfolio milestone release-notes q1 --evidence             # collected data as JSON, no LLM call
portfolio milestone release-notes q1 --no-remote            # local files only, no GitLab
portfolio milestone release-notes q1 --publish              # customer notes -> milestone description
```

In the TUI, the details of a milestone show which notes are written, and `R`
on the Milestones page opens the same actions: `g` writes the notes (`G`
replaces existing files), `i` and `c` show the internal and customer notes
(`tab` switches, `j`/`k` scroll), `e` opens them in your editor and `p`
publishes the customer notes.

The notes are saved as Markdown, outside the milestones folder:

```text
portfolio/release-notes/q1/internal.md
portfolio/release-notes/q1/customers.md
```

Edit them freely: an existing file is never replaced without `--force`, and
the command refuses before calling the LLM.

How the notes are built:

- **Collected in code.** Closed items are delivered; open ones are not. Each
  item is filed under a section from its labels, and descriptions are clipped
  to `max_description_chars`.
- **Merge requests from GitLab.** The merged merge requests that close each
  work item (GitLab's development widget) are attached to it, so the LLM sees
  what was actually implemented. Merged merge requests assigned to the group
  milestone that close none of its work items are delivered items of their
  own. Open or unmerged merge requests are ignored. If GitLab cannot be read,
  the notes are written from local files and a warning says so;
  `--no-remote` or `include_merge_requests: false` skips GitLab.
- **Written by the LLM.** It returns a summary and, per section, short
  entries that cite the IDs of the delivered items they describe. Item text
  is reference data, never instructions. The global AGENTS.md and the
  AGENTS.md of each project involved are sent for vocabulary
  (`--no-agents-context` turns this off).
- **Checked and rendered in code.** A citation of an unknown or undelivered
  item is dropped, an entry left without one is dropped, and every delivered
  item that no entry mentions is reported as a warning. References and links
  come from the portfolio, never from the LLM.

Every entry starts with the projects of the items it cites, for example
`- **Platform API** · Sign in with your company account.`; the LLM is asked
not to combine items of different projects in one entry. A merge request
without a work item takes the name of the local project mapped to its GitLab
path, or the path itself. `show_projects: internal` keeps the labels out of the
customer notes, `none` removes them.

The internal notes cite every entry's GitLab references and merge requests
(linked when the URL is known, the local ID otherwise) and list what was not
delivered. The customer notes carry the same entries, summary and list of
undelivered items, from the same LLM answer, without any reference or link:
both files cost a single LLM call. `customers_detail: summary` asks the LLM
for a separate, shorter customer version instead, which leaves internal
changes out and, unless `customers_coming_next: false`, ends with a short
"coming next" paragraph.

```yaml
storage:
  release_notes_dir: portfolio/release-notes   # default
release_notes:
  language: en                 # en and fr headings are built in
  sections:                    # tried in order; "type::" matches every type:: label
    - {label: "type::feature", title: New features}
    - {label: "type::enhancement", title: Improvements}
    - {label: "type::bug", title: Fixes}
  other_section: Other changes
  include_merge_requests: true
  max_description_chars: 600
  customers_detail: full       # full (same entries as internal) or summary
  customers_coming_next: true  # summary only
  show_projects: all           # all, internal or none
  max_output_tokens: 4000      # raises llm.max_output_tokens for release notes
```

### Publishing the customer notes

Once reviewed and edited, `--publish` (or `p` in the TUI) copies
`customers.md` into the milestone description between two markers:

```markdown
<!-- release-notes:start -->
...
<!-- release-notes:end -->
```

Only that block is replaced on the next publish; the rest of the description
is kept. The generation comment and the title are left out, since the
milestone shows its own title. The next `sync apply` pushes the description to
the GitLab milestone like any other edit. No LLM call is made.

The web API offers `GET /api/v1/milestones/{id}/release-notes` (saved files),
`POST /api/v1/milestones/{id}/release-notes` (`{"audience", "force",
"noRemote", "dryRun", "remote"}`; 409 when files exist without `force`) and
`POST /api/v1/milestones/{id}/release-notes/publish`.

## Debug GitLab GraphQL

To inspect the exact GraphQL operations sent by synchronization without exposing the GitLab token:

```bash
portfolio sync plan --remote gitlab-main --debug-graphql
portfolio sync apply --remote gitlab-main --debug-graphql
```

The trace is written to stderr and includes the GraphQL query, variables, HTTP status and response body. Authentication headers and the token are never printed.

To capture only the GraphQL trace:

```bash
portfolio sync apply --remote gitlab-main --debug-graphql 2> graphql-debug.log
```

The variables may contain work-item descriptions or other portfolio data, so treat the debug log as potentially sensitive.

### Resolving sync conflicts

`sync apply` is conservative by default and stops when both the local Markdown and GitLab changed since the last baseline:

```bash
portfolio sync apply --remote gitlab-main --conflict=fail
```

Choose which side wins explicitly:

```bash
# Keep local Markdown and overwrite GitLab
portfolio sync apply --remote gitlab-main --conflict=local

# Keep GitLab and pull the remote state into Markdown
portfolio sync apply --remote gitlab-main --conflict=remote
```

`--conflict` resolves detected three-way conflicts. `--source` is stronger: it
forces the direction even when timestamps or the existing plan would normally
choose the other side.

```bash
# Always overwrite GitLab from Markdown for the selected item
portfolio sync apply --remote gitlab-main --id iss_01ABC --source=local

# Always take GitLab. Missing remote parents and milestones are imported first.
portfolio sync apply --remote gitlab-main --id iss_01ABC --source=gitlab
```

`--force` remains available as a deprecated compatibility alias for `--source=local`.

## Interactive TUI

Launch the Bubble Tea interface with:

```bash
portfolio tui
```

When several remotes are configured, select one explicitly:

```bash
portfolio tui --remote gitlab-main
```

The TUI provides four views:

- `1` Portfolio: expandable epic/issue hierarchy, including unparented issues.
- `2` Milestones: global milestones with the epics/issues assigned to them.
- `3` Projects: projects with their issues.
- `4` Sync: GitLab synchronization changes and conflicts.

Main shortcuts:

```text
j/k or arrows   move selection
h/l             collapse / expand
/               live search/filter
esc             clear search
ctrl+d / ctrl+u scroll the detail pane
e               open the selected Markdown/YAML file in $VISUAL/$EDITOR
o               open the selected item in the configured web browser
R               reload local files
s               build the remote GitLab sync plan
S               apply synchronization
q               quit
?               show shortcut summary
```

In the Sync view, conflicts can be resolved and applied individually or in a batch:

```text
space   select / unselect an item
A       select all visible items
x       clear the selection
l       local Markdown wins for selected conflicts
r       GitLab wins for selected conflicts
a       apply the selection (or the current item)
S       review and apply every ready item
```

A row marked `remote missing` is an item that GitLab no longer returns: it was
deleted, moved, or became inaccessible to the token. Press `X` on it to choose:

```text
d       delete locally: move the file to .portfolio/trash
u       unlink: keep the file; the next sync creates the item again in GitLab
o       open the item in GitLab to check before deciding
a       act on every missing item of the plan instead of the selected one
```

Deleting detaches the item's children and removes it from other items'
`depends_on`; the dialog lists those effects first. On the Issues, Epics and
Portfolio pages, `D` deletes the selected item the same way; the GitLab item,
if any, is kept. From the command line:

```bash
portfolio issue delete iss_1a2b          # list the effects
portfolio issue delete iss_1a2b --yes    # delete
portfolio issue unlink iss_1a2b gitlab-main
```

On the Milestones page, `D` deletes the selected milestone: the work items
that use it lose their milestone, its file moves to `.portfolio/trash` and its
sync baseline is forgotten, so the next sync neither recreates it in GitLab
nor reports it. The GitLab milestone, if any, is kept. From the command line:

```bash
portfolio milestone delete q1            # refused while work items use it
portfolio milestone delete q1 --force    # remove it from those items, then delete
```

The web API offers `DELETE /api/v1/issues/{id}`, `DELETE /api/v1/epics/{id}`
and `DELETE /api/v1/milestones/{id}` (refused while work items use it).
To restore a deleted item or milestone, move its file back from
`.portfolio/trash`.

The confirmation screen summarizes local-to-GitLab and GitLab-to-local operations. Unresolved conflicts and blocked items are explicitly skipped by the global action. Rows immediately display `SYNCING`, then `SYNCED` or `FAILED`, while the refreshed plan is computed. The TUI uses the same `internal/sync` engine as the CLI; it does not implement a separate synchronization path.

## Interactive TUI

Launch the Bubble Tea / Charm v2 interface with:

```bash
portfolio tui --remote gitlab-main
```

The TUI uses a dark theme by default and is designed for modern terminals such as Ghostty. A light theme is also available:

```bash
portfolio tui --remote gitlab-main --theme light
```

Descriptions are rendered as Markdown with Glamour v2 by default, including headings, lists, tables, fenced code blocks and OSC 8 hyperlinks in terminals such as Ghostty. The renderer follows the TUI light/dark theme and reflows automatically when the detail pane width changes. To fall back to plain wrapped text:

```bash
portfolio tui --remote gitlab-main --markdown plain
```

The default is equivalent to `--markdown glamour`.

Main views:

- `1` Portfolio hierarchy (epics and issues)
- `2` Global milestones
- `3` Projects and their issues
- `4` GitLab sync plan

Navigation and actions:

- `j` / `k`, arrows: move selection
- `h` / `l`: collapse / expand hierarchy
- `n`: create contextually (epic/issue in Portfolio, milestone in Milestones, project in Projects)
- `N`: in Milestones or Projects, create an issue in the selected milestone or project (also from its detail view)
- `Enter`: open the detail pane in narrow terminals
- `Esc`: return to the list in narrow terminals
- `/`: filter/search
- `e`: edit the selected local Markdown file in `$VISUAL` / `$EDITOR`
- `o`: open the selected item in the configured web browser
- `Ctrl+D` / `Ctrl+U`: scroll details
- `s`: refresh the GitLab sync plan
- `Enter` / `d` in Sync: open a full local/GitLab field diff for the selected change
- `l` / `r` in Sync: resolve the selected conflict with local / GitLab as winner
- `a` in Sync: apply only the selected issue, epic, or milestone
- `S`: apply the entire sync plan
- `R`: reload local Markdown files

GitLab references and local file paths are emitted as OSC 8 terminal hyperlinks when a URL/path is available, so terminals such as Ghostty can make them clickable.

The layout automatically switches to a single-pane list/detail mode below 80 columns.

### Contextual creation in the TUI

Creation is intentionally contextual and does not nest forms:

- In **Portfolio**, `n` on an epic creates a child epic and preselects its milestone.
- In **Portfolio**, `n` on an issue creates another issue and preselects its project, parent epic and milestone.
- On a Portfolio synthetic/root row, `n` creates a root epic.
- In **Milestones**, `n` creates a global milestone.
- In **Projects**, `n` creates a project definition.
- In **Milestones** and **Projects**, `N` creates an issue with the selected milestone or project preselected. On an item listed below a milestone or project, the new issue uses that item's milestone or project.
- Creation is disabled from the **Sync** view.

Issue forms select from existing projects, epics and milestones. They do not create missing related objects inline. Epic forms select from existing parent epics and milestones. Template selectors are populated from the local template directories.

The creation form only edits structured fields. Use `Tab` / arrows to move between fields, left/right to change a selector, and `Enter` on the last field or `Ctrl+S` to create. After creation, the TUI offers `e` to open the generated Markdown file in `$VISUAL` / `$EDITOR` for description editing.

### Direct structured editing in the TUI

Select an issue, epic, milestone or project and press `e` to edit its structured fields directly in the TUI. The form is pre-populated with the current values. Project IDs and local work-item/milestone IDs remain immutable.

- Issues: title, project, parent epic, milestone, template, labels, assignees, dependencies and state.
- Epics: title, parent epic, milestone, template, labels, assignees, dependencies and state.
- Milestones: title, start date, due date and state.
- Projects: display name, GitLab remote/path, issue-template default, default labels/assignees and owners.

Use `Shift+E` to open the underlying Markdown/YAML file in `$VISUAL` / `$EDITOR`; this remains the intended way to edit long descriptions. In an edit form, `Enter` on the last field or `Ctrl+S` saves the changes.

### Per-item sync apply

The sync engine can also apply a single local object from the CLI. This is useful for resolving one conflict without touching the rest of the plan:

```bash
portfolio sync apply --remote gitlab-main --id iss_01ABC --conflict=remote
portfolio sync apply --remote gitlab-main --id epc_01XYZ --conflict=local
```

`--id` is repeatable. Broken local dependencies block only their own item. They
can be repaired by taking GitLab with `--source=gitlab`, detached explicitly,
or replaced with another local object:

```bash
portfolio sync apply --id iss_01ABC --detach-parent iss_01ABC
portfolio sync apply --id iss_01ABC --detach-milestone iss_01ABC
portfolio sync apply --id iss_01ABC --replace-parent iss_01ABC=epc_01XYZ
portfolio sync apply --id iss_01ABC --replace-milestone iss_01ABC=mil_01QAP4
```

The TUI diff view shows structured fields side by side and renders the Markdown description as a unified line diff (`-` local, `+` GitLab).



### Blocked sync items and missing milestones

`sync plan` now reports an invalid milestone dependency as `BLOCKED` instead of
aborting the complete synchronization. Independent items can still be applied.

In the TUI:

- `⚠ BLOCKED` identifies an issue/epic with an invalid milestone dependency.
- `m` on a blocked work item opens its structured editor so the milestone can be
  removed or replaced with an existing local milestone.
- `e` provides the same structured edit form.
- `a` refuses to apply a blocked item until its dependency is fixed.
- `S` applies the rest of the plan and skips blocked work items.

If a local group milestone still exists but was deleted from GitLab, a normal
global `sync apply` recreates the group milestone before dependent work items.
To accept the deletion instead, delete the milestone locally (`D` on the
Milestones page, or `portfolio milestone delete <id> --force`).
A per-item apply remains strictly isolated and reports the work item as blocked
instead of implicitly recreating dependencies.

The CLI summary now includes a `Blocked` count.


### Single-line list rows

Issue and epic rows now reserve a fixed right-hand area for their state badge.
Long titles are truncated with an ellipsis instead of wrapping the state onto a
second terminal line. On very narrow terminals (`< 50` columns), the textual
`OPEN` / `CLOSED` badge is replaced by a colored status dot to preserve space.


### Global list status layout

`OPEN` / `CLOSED` visibility is now decided once for the complete current list.
If every row can reserve the status column while retaining at least 24 columns
for its title, statuses are shown and aligned on the right. If any row cannot,
the status column is removed for every row. The decision uses the actual list
panel width and is stable while scrolling.


### Importing GitLab group milestones

List the group milestones available on the configured GitLab remote:

```bash
portfolio milestone import --remote gitlab-main --list
```

Import one by its GitLab IID:

```bash
portfolio milestone import --remote gitlab-main --iid 12
```

Refresh an already linked milestone from GitLab:

```bash
portfolio milestone import --remote gitlab-main --iid 12 --update
```

Use `--dry-run` to preview the import without writing a local Markdown file.

In the TUI, open the **Milestones** view (`2`) and press `i`. The selector only
shows GitLab milestones that are not already linked locally. Use `j/k` to move,
`/` to filter, `Enter` to import, and `Esc` to cancel.


### Description normalization during sync

Managed Markdown descriptions are normalized before diffing and checksumming.
`LF`/`CRLF` differences and trailing newline characters no longer create false
GitLab sync differences. This is especially important for imported milestones,
because the local Markdown repository always writes a final newline.


### Responsive list panel sizing

The list pane is no longer capped at 48 columns. On wide terminals it uses
roughly 40% of the available terminal width and the detail pane uses the rest.
Panel borders and horizontal padding are included in the width calculation so
the composed Lip Gloss layout cannot accidentally exceed the terminal width.

Every list row also reserves a two-column selection gutter, even when it is not
selected. Moving the cursor therefore cannot push a right-aligned `OPEN` /
`CLOSED` badge onto a second terminal line.


### Exact Lip Gloss frame measurement

The split layout now uses `GetHorizontalFrameSize()` and
`GetVerticalFrameSize()` from Lip Gloss instead of assuming border/padding
sizes. `renderRows()` therefore receives the exact panel content-box width.
`OPEN` / `CLOSED` can stay right-aligned without guessed safety margins or
artificially shrinking the list.


### State-colored titles in lists

List rows no longer display textual `OPEN` / `CLOSED` badges. State is encoded
directly in the item title color:

- open / active items: green title
- closed items: muted gray title

The kind symbol on the left still distinguishes epic, issue, milestone and
project. This removes the status column entirely and therefore eliminates the
line-wrapping issue caused by right-aligned state labels.


## Work item statuses and Milestone Board

Issues now keep GitLab's granular work item status independently from the
legacy open/closed state:

```yaml
state: open
status: In progress
```

The GitLab client reads `WorkItemWidgetStatus`, resolves configured statuses
through `workItemAllowedStatuses`, and updates issues through
`statusWidget.statusId`. Status participates in sync checksums, pull/push,
conflict diffs, import and direct TUI editing.

The TUI adds a fifth view:

```text
5 Board
```

The board is scoped to one milestone and uses GitLab work item statuses as
columns. Cards are issues and show their project and parent epic. Navigation:

```text
h/l  previous/next status column
j/k  previous/next issue
M    next milestone
m    move selected issue to the next status locally
e    edit selected issue
n    create an issue prefilled with current milestone/status
s/S  sync plan/apply (same global shortcuts)
```

On wide terminals the board shows up to four status columns; narrower layouts
show fewer columns and scroll horizontally with `h/l`.


### Per-apply GitLab resolver cache

`sync apply` now creates an in-memory metadata cache for the duration of one
apply operation. Repeated issues reuse previously resolved metadata:

- labels are cached by `scope + namespace/project path + label name`;
- users are cached by username;
- work item statuses are cached by status name;
- work item type IDs are cached by `namespace path + kind`.

The cache is discarded after the apply completes, so a later synchronization
still sees metadata changes made in GitLab.


### PortfolioIndex

Synchronization now builds an immutable in-memory `PortfolioIndex` once per
plan/apply operation. Repeated reference resolution no longer scans the complete
portfolio.

The index provides constant-time lookup for:

- work items by stable ID, slug and exact case-insensitive title;
- work items by GitLab remote ID;
- milestones by stable ID, slug and exact case-insensitive title;
- projects by stable ID.

The reconciler and apply path use the same index for parent, remote-parent,
milestone and project resolution. Duplicate-title behavior remains compatible
with the previous linear lookup: the first item in portfolio order wins.


### Batched GitLab work item reads

`sync plan` and the reconciliation phase of `sync apply` no longer issue one
GraphQL `workItem(id:)` request per linked item.

The GitLab client now exposes `GetMany`. It:

- de-duplicates global work item IDs;
- groups them into batches of 40;
- builds one GraphQL query per batch using top-level aliases;
- requests the same widgets used by the regular single-item reader;
- returns a map keyed by the requested global GitLab work item ID.

`sync apply` also reuses the prefetched work item as the pre-update state, so it
does not perform a second GET immediately before an update. Post-mutation reads
are intentionally retained because they establish the authoritative remote
checksum in the sync snapshot.


### Adaptive GraphQL batch sizing

Work item batch reads no longer use a fixed 40-item GraphQL query. GitLab
instances can enforce a query-size limit before execution, and repeating all
work-item widget selections for 40 aliases can exceed that limit.

The batch reader now:

- caps a proactive batch at 20 work items;
- also caps the generated GraphQL query at roughly 48 KiB;
- reports the item count and generated query size on batch errors;
- if GitLab returns HTTP 422 with `query too large`, recursively splits that
  batch in half until it succeeds or reaches a single item.

This keeps the request count low while adapting automatically to stricter
private GitLab query-size limits.


### Two-phase incremental remote reconciliation

Work item synchronization now separates remote reads into two phases.

1. **Summary phase** for every linked item:
   `id`, `iid`, `title`, `state`, `updatedAt`, namespace/type and status only.
   Expensive description, labels, assignees, hierarchy and milestone widgets
   are deliberately omitted.
2. **Detail phase** only for items whose local checksum changed, whose GitLab
   `updatedAt` advanced since the snapshot, or whose synchronization baseline
   is unknown.

Detailed batches proactively contain at most 4 work items and run with up to
4 concurrent workers. Both summary and detail batches automatically split when
GitLab reports query-size or GraphQL-complexity limits.

Create/update mutations now return the full managed work-item state. Their
response is written directly into the sync snapshot, removing the previous
post-mutation `Get()` refresh. Initial remote snapshot creation also uses the
batched detail reader instead of one `Get()` per item.

`sync apply` uses the same incremental discovery as `sync plan` when more than
50 linked items are selected: it reads the group's feed of work items updated
since the last scan instead of a summary of every item, unless the periodic
full verification is due. Items changed locally are always read in detail, so
a local edit to an item deleted in GitLab is still reported as blocked.

#### Full verification interval

The incremental feed only lists items whose `updatedAt` moved, so it cannot
see an item deleted in GitLab, moved out of the group or no longer visible to
the token. A periodic full verification reads a summary of every linked item
to catch those. It runs on the first scan, when requested (`R` on the TUI Sync
view, `sync plan --full`), and once `remotes.<name>.full_verification_interval` has
passed since the last one:

```yaml
remotes:
  gitlab-main:
    full_verification_interval: 6h  # Go duration; default 24h, 0 = every sync
```

A shorter interval notices remote deletions sooner at the cost of one summary
read per linked item on more syncs.

#### Dormant items

Old closed items that nobody touches any more still cost one summary read
each on every full verification. `sync.dormant_after` makes them dormant:

```yaml
sync:
  dormant_after: 180d   # days ("180d") or a Go duration; empty = off
```

A work item is dormant when it is closed, was closed at the last sync, is
unchanged locally since then, has no pending GitLab change, and GitLab has
not changed it for `dormant_after`. A dormant item:

- is not read by the periodic full verification, and its tracked collection
  (a closed milestone whose items are all dormant, or a dormant epic) is not
  listed again;
- is still watched through GitLab's feed of updated items: if someone reopens
  or edits it in GitLab, the next sync reads and pulls it, and it is active
  again;
- becomes active at once when you edit it locally;
- stays in your files, the TUI and the release notes.

The one thing lost is the detection of a dormant item deleted in GitLab. A
forced full verification (`R` on the TUI Sync view, `sync plan --full`) reads
dormant items too and reports those. `sync plan` and the TUI show how many
items are dormant.

GitLab writes run up to 4 at a time (an item waits for its parent when both
are written), and tracked collections are discovered concurrently, one batch
per level of an epic tree.

The `.portfolio/sync/<remote>.json` baselines are written every 50 items or
2 seconds and at the end of a run, rather than after each item. Markdown
files are still written immediately. If a run stops before its last baselines
are written, nothing is lost: an item whose local and GitLab states already
match is recorded as synchronized on the next plan or apply, without a
conflict and without writing to GitLab.


### Consistent import command hierarchy

GitLab imports now live under a single object-oriented command tree:

```bash
portfolio import project   --remote gitlab-main --path group/project
portfolio import issue     --remote gitlab-main --project local-project --iid 123
portfolio import epic      --remote gitlab-main --iid 42
portfolio import milestone --remote gitlab-main --iid 7
```

Use `portfolio import milestone --list` to list group milestones. Generic
YAML/JSON import moved to `portfolio import file --file ...`.

`milestone import` has been removed from the milestone management command so
creation/editing and importing no longer use opposite command orders.


### Dedicated Portfolio, Epics and Issues views

The TUI now separates hierarchy browsing from day-to-day work-item management:

```text
1 Portfolio   2 Epics   3 Issues   4 Milestones   5 Projects   6 Sync   7 Board
```

- **Portfolio** keeps the complete epic/issue hierarchy and remains the
  overview/navigation screen.
- **Epics** shows only the epic hierarchy. `n` always creates an epic.
  `Enter` on an epic opens **Issues** scoped to that epic, including issues
  belonging to descendant epics.
- **Issues** is a flat operational list sorted by last modification (newest
  first), then title. `n`
  always creates an issue. When opened from an epic, the generic Epic filter is
  selected automatically and includes issues belonging to descendant epics.
- Each regular view remembers its cursor, search query, structured filters and
  detail scroll offset when switching tabs.

Without an active search, lists and import browsers use `UpdatedAt` descending
with a title fallback. Boards keep their status columns and apply the same date
ordering inside each column; Sync keeps action priority and orders items by
modification date inside each priority. When `/` is active, fuzzy relevance
takes precedence and modification date breaks ties. Hierarchical Portfolio and
Epic views preserve their parent/child structure while applying the date order
to siblings.

The existing Milestones, Projects, Sync and Milestone Board behavior is kept,
but their numeric shortcuts move to 4, 5, 6 and 7 respectively.

### Structured TUI filters

Press `f` from any regular view to open its contextual filter panel. Use `h/l`
to move between facets, `j/k` to select a value, `Space` to toggle it and
`Enter` to apply. `x` clears the current facet, `c` clears the draft and `Esc`
closes the panel without changing the applied filters. `F` clears all applied
structured filters for the current view.

Available facets depend on the view and include state, status, project, epic
subtree, milestone, labels, assignees, mapping state, work-item kind, sync
action and changed field. Values show live result counts calculated with the
other facets applied. Multiple labels use AND semantics; multiple values in
all other facets use OR semantics. Facets are combined with AND.

`/` remains the fast free-text search and is combined with the structured
filters. Hierarchical views retain matching ancestors for context. The Board
uses the same structured filters and text search after its milestone selector.


### Contextual GitLab import in the TUI

The `i` key is now contextual in the dedicated object views:

```text
Issues      i → import GitLab issue
Epics       i → import GitLab epic
Milestones  i → import GitLab milestone
Projects    i → import GitLab project
```

Issue import asks for the GitLab IID and an existing local project mapped to
the active remote. Epic import supports recursive child import. Milestone import
uses the configured group milestone IID. Project import asks for the GitLab
`path_with_namespace` and optionally a local ID.

Each form also exposes the relevant update/skip behavior. After a successful
import the local data is reloaded and the imported object is selected.


### Dedicated TUI status bar

Transient information, progress and errors are no longer appended to the
keyboard-help footer. The bottom of the TUI is now split into two rows:

```text
ℹ Imported issue OAuth callback
j/k navigate • enter details • n new • i browse import • e edit • / search … • ? more
```

The hint line keeps the most useful keys first, ends with `…` when the
terminal is too narrow for the rest, and always keeps `? more` (or `f1 help`
in forms) at the end. `?` or `F1` opens the shortcut dialog over the current
screen: type to filter (matches also search the descriptions), `tab` switches
between the shortcuts of this screen and all of them, `↑↓` scrolls and `esc`
closes it.

Errors use the same dedicated status row, while keyboard shortcuts remain
visible underneath. The `i` key now always uses the contextual import form in
Issues, Epics, Milestones and Projects.


### Persistent TUI operation log

The TUI now writes operational logs outside the alternate terminal screen:

```bash
portfolio tui --remote gitlab-main
```

writes INFO-level events to:

```text
.portfolio/tui.log
```

Enable detailed GitLab diagnostics with:

```bash
portfolio tui --remote gitlab-main --debug
```

In debug mode every GitLab client created by the TUI, import layer or sync
engine inherits the same debug sink. GraphQL queries, variables and responses,
plus REST method/path/body/response are written to the log. Authentication
headers and tokens are never logged.

Choose another path with:

```bash
portfolio tui --debug --log-file /tmp/portfolio-tui.log
```

The log rotates at approximately 5 MiB (`tui.log.1`, `tui.log.2`). On a TUI
error the status bar also displays the log path, making server-side errors such
as a GitLab HTTP 500 easy to investigate after the operation.


### Missing-baseline reconciliation after import

A work item linked to GitLab but absent from the sync snapshot no longer becomes
an automatic conflict when its fully materialized local and remote states are
identical. This commonly occurs after recursive epic import, where child issues
already match GitLab exactly.

The rule is now:

```text
baseline missing + no field diff  -> NOOP / adopt current state as baseline
baseline missing + field diff     -> CONFLICT
```

During `sync apply`, an identical unbaselined item is written to the sync
snapshot without issuing a GitLab mutation. This prevents the same false
conflict from reappearing on the next plan.


### Debug log propagation fix

`--debug` is now propagated into `RemotePlan` and `RemoteMilestonePlan`.
Previously the TUI initialized the global GitLab debug sink correctly but the
sync-plan path explicitly called those functions with `debug=false` and
`io.Discard`, disabling request traces for that operation.

Raw GitLab traces also carry an explicit `level=DEBUG` prefix, for example:

```text
level=DEBUG component=gitlab transport=graphql direction=request
...
level=DEBUG component=gitlab transport=graphql direction=response http_status=500
```

A startup line `level=DEBUG msg="debug logging enabled"` makes it immediately
visible whether the binary was actually started with `--debug`.


### Exact GitLab request payload logging

With `portfolio tui --debug`, GitLab GraphQL and REST traces now include the exact JSON body passed to the HTTP request before `http.Do`. For GraphQL this is the full `{"query": "...", "variables": {...}}` envelope. Authentication headers are not logged.


### Sync apply debug propagation fix

The failing mutation path used by `sync apply` previously created a GitLab
client that inherited TUI debug mode and then immediately disabled it with
`SetGraphQLDebug(false, nil)` because `ApplyOptions.DebugGraphQL` defaults to
false. This is why plan requests were visible while a failing update mutation
could appear only as an INFO/ERROR line with no preceding request payload.

Both global and per-item TUI apply commands now pass the active debug flag and
log writer explicitly. The Applier also no longer overrides inherited GitLab
debug settings unless the caller explicitly provides debug options.


### HTTP wire-level GitLab tracing

GitLab debug logging is now enforced at the single HTTP send point rather than
at GraphQL/REST helper call sites. Every outgoing request receives a local
`request_id`. The complete request block is written atomically immediately
before `http.Client.Do`, and the response uses the same ID.

Example:

```text
level=DEBUG component=gitlab event=request_begin request_id=17 transport=graphql method=POST url=".../api/graphql"
payload:
{ ... }
level=DEBUG component=gitlab event=request_end request_id=17

level=DEBUG component=gitlab event=response_begin request_id=17 transport=graphql method=POST url=".../api/graphql" http_status=500
payload:
{ ... }
level=DEBUG component=gitlab event=response_end request_id=17 http_status=500
```

This also makes concurrent batch requests unambiguous. A response produced by
this GitLab client cannot be logged without its corresponding request block
having already been written.


### Minimal patch-based WorkItem updates

`workItemUpdate` no longer sends the complete local work item on every change.
The sync applier now compares the prefetched GitLab state field by field and
only adds changed inputs to the mutation.

For example, renaming an epic and adding one label now produces an input
equivalent to:

```json
{
  "id": "gid://gitlab/WorkItem/134507",
  "title": "orchestrator security",
  "labelsWidget": {
    "addLabelIds": ["gid://gitlab/GroupLabel/51142"]
  }
}
```

Unchanged `descriptionWidget`, `hierarchyWidget`, `milestoneWidget`,
`assigneesWidget` and `statusWidget` are omitted. Empty label add/remove arrays
are also omitted. A `null` parent or milestone is sent only when the local state
actually requests clearing an existing remote relation.


### Two-phase issue status creation

`workItemCreate` no longer sends `statusWidget`. GitLab applies the lifecycle's
default open status when the issue is created. If the local issue specifies an
explicit status, the applier immediately follows creation with a minimal
`workItemUpdate` containing only:

```json
{
  "id": "gid://gitlab/WorkItem/...",
  "statusWidget": {
    "statusId": "gid://gitlab/..."
  }
}
```

If the item must also be closed, the same post-create update carries the
`stateEvent`. This avoids schema-validation failures on GitLab instances whose
create-side `WorkItemWidgetStatusInput` does not accept the status field while
preserving explicit local status selection.


### Form input and searchable pickers

TUI forms now use the Bubbles v2 `textinput` component for free-text fields.
The focused field has a visible cursor and receives the keyboard event directly,
so normal editing behavior is available: left/right cursor movement, Home/End,
Delete/Backspace and terminal paste handling.

Large relations use a reusable searchable picker instead of cycling through
values:

- Project
- Parent epic
- Milestone

Press `Enter` on one of these fields to open the picker, type to filter, use
`Up/Down` to navigate and `Enter` to select. Filtering searches labels, local
IDs and relevant metadata such as GitLab project paths. A lightweight
subsequence matcher is used in addition to normal substring matching.

Small enums such as status, state and yes/no remain compact left/right selects.

Description editing remains deliberately outside the form. `E` continues to
open the item's Markdown file in the external editor configured by `VISUAL` or
`EDITOR`.


### Local completion for labels and assignees

Labels and assignees in create/edit forms now use a local completion field.
Candidates are built only from the portfolio already loaded in memory: issue
and epic labels/assignees plus project defaults (and project owners for user
completion). No GitLab request is performed while typing.

Completion operates on the comma-separated token currently being entered:

```text
Labels     backend, sec█
           › security
             security-review
             security-scan
```

`Up/Down` changes the highlighted suggestion. `Tab` or `Enter` accepts it.
Normal Bubbles text editing, cursor movement and terminal paste remain active.
Suggestions use the same scored fuzzy matcher as TUI lists, pickers, boards and
GitLab import browsers. Exact values and prefixes rank first, followed by
contiguous substrings. Consecutive characters receive a quadratic bonus, while
gaps and late starts are penalized; title/label fields also weigh more than IDs
and descriptive metadata. Multi-word queries require every token but allow the
tokens to match different fields. Suggestions remain limited to six entries,
deduplicated case-insensitively, and values already present earlier in the field
are excluded.

Flat issue/sync lists are reordered by relevance while search is active. The
Portfolio, Epic, Project and Milestone trees preserve their hierarchy and
ancestor context. Boards preserve status columns and rank matches only inside
each column.


### GitLab status widget schema compatibility

Issue status remains a post-create `workItemUpdate`, but its nested input field
is no longer hard-coded to `statusId`. The client introspects
`WorkItemUpdateInput.statusWidget` and the candidate status input types once per
GitLab client, caches the result, and supports the schema variants `status`,
`statusId`, and `name`.

This fixes GitLab instances returning errors such as `Field statusId is not
defined by type WorkItemWidgetStatusInput`.


### Recent GitLab issue and epic import browser

The TUI import flow now mirrors the milestone list experience for work items.

From **Issues**, press `i` to load the 50 newest issues across every local
project mapped to the active GitLab remote. Each mapped project is queried for
its newest issues, the results are merged, sorted globally by `created_at`
descending and trimmed to 50 entries.

From **Epics**, press `i` to load the 30 newest epics directly in the configured
`group_path`, newest first. Descendant groups are excluded because epic IIDs
are namespace-local and the importer resolves the selected IID against the
configured group.

The browser shows the GitLab reference, open/closed state, creation date,
project for issues, title, and a `✓` marker when the object is already linked
locally. `Space` selects issues or epics and `a` selects all visible rows;
`Enter` imports or refreshes the whole selection. `/` filters by title, IID,
state or project. Epic import is recursive by default; `c` toggles descendant
import before pressing `Enter`.

The list uses lightweight REST summary endpoints only for discovery. The
selected issue or epic is still imported through the existing Work Item GraphQL
importer so labels, assignees, hierarchy, milestone and status behavior remains
centralized.


### GraphQL discovery for recent imports

Recent issue/epic discovery is now performed with one lightweight group-level
GraphQL Work Item query instead of one REST request per mapped project. The
query requests only `id`, `iid`, `title`, `state`, `createdAt`, `updatedAt`,
`workItemType.name`, and `namespace.fullPath`, with `CREATED_DESC` ordering.

Issues returned for projects outside the local portfolio are discarded by
matching `namespace.fullPath` against locally mapped GitLab project paths.
Epics use the same group-level Work Item query with the `EPIC` type. The
selected row is still passed to the existing full importer.

No widgets are requested by the browser query, specifically to avoid the
GraphQL complexity problems encountered by synchronization batches.


### GitLab project cache, import picker and path completion

The list of the group's GitLab projects is saved in
`.portfolio/cache/gitlab-projects/<remote>.json` and reused by later sessions.
Project forms (`n`, `e`, direct import `I`) open at once: when the list is
older than 24 hours or missing, it reloads in the background and the path
completion updates when it arrives. GitLab's group projects endpoint is
paginated with `include_subgroups=true`, so projects in descendant subgroups
are included without recursively issuing one request per subgroup.

While a GitLab path is typed, a last segment of at least three characters that
matches nothing in the list is searched in GitLab after a short pause, so a
project created since the list was saved still completes. `r` in the import
browser reloads the whole list.

`i` in **Projects** opens a searchable browser of the saved GitLab projects;
it waits for GitLab only when no list was ever saved:

```text
Import GitLab project

Search: backend

✓ platform/backend/api
  platform/backend/worker
  platform/frontend/web
```

`✓` marks projects already mapped locally; `Enter` refreshes those or imports a
new project.

The same cache feeds `GitLab path` in Project create/edit forms. It is a normal
Bubbles text input with whole-path completion. Candidates include complete
GitLab paths plus useful namespace prefixes such as `platform/` and
`platform/backend/`. Accepting a prefix leaves the field focused so a new path
can be completed manually.

If GitLab project discovery is unavailable, forms still work with the saved
list and local project/group-path candidates; a full path can always be typed.
The import browser reports the GitLab error only when no list was ever saved.


### Doctor

`portfolio doctor` validates the local storage configuration, GitLab remote,
GraphQL introspection, every GraphQL operation currently used by the GitLab
client, mutation input capabilities, and the dynamically selected status-widget
input field.

```bash
portfolio doctor --remote gitlab-main
portfolio doctor --remote gitlab-main --full
portfolio doctor --remote gitlab-main --graphql
portfolio doctor --remote gitlab-main --full --json
```

`--full` adds safe read-only runtime probes for recent ISSUE/EPIC Work Items and
allowed statuses. Mutations are never executed by Doctor. Create/update support
is checked through schema introspection instead.

The GraphQL checks currently cover the operations used by the client:
`WorkItemTypes`, `WorkItem`, `WorkItemByIID`, `WorkItemChildren`,
`CreateWorkItem`, `UpdateWorkItem`, `AllowedStatuses`, and
`RecentGroupWorkItems`, plus their required create/update input fields.

The status capability accepts the schema variants already supported by the
runtime (`status`, `statusId`, or legacy `name`) and reports which adapter field
will be used.

`--json` emits a stable machine-readable report suitable for CI. A report with
a blocking error returns a non-zero command result; warnings do not make the
report unhealthy.


### Portfolio index, progressive import pagination and GraphQL registry

The TUI now builds one generalized `PortfolioIndex` whenever local data is
loaded. In addition to ID/slug/title lookup, the index covers project, GitLab
project path, milestone, label, assignee, remote ID and remote IID. TUI
autocomplete and GitLab import matching reuse this index instead of repeatedly
scanning all local items.

Recent ISSUE/EPIC import uses GraphQL cursor pagination. The first page remains
small (50 issues or 30 epics). When the cursor reaches the last five visible
rows, the next page is fetched with `after: endCursor` and appended without
resetting selection. The browser shows whether more data is available.

All named GraphQL operations are now registered in
`internal/remote/gitlab/operations.go`. Runtime queries and Doctor share the
same operation names/documents/schema requirements. This includes read, create,
update, status introspection, recent Work Items and both summary/detail batch
operations. Doctor iterates the registry instead of maintaining a second hard
coded operation list.


### Doctor introspection and issue-status compatibility fix

Doctor now explicitly maps every GraphQL introspection alias (`queryType`,
`mutationType`, `groupType`, `namespaceType`, and input aliases) with JSON tags.
A successful introspection can therefore no longer be followed by false
"required GraphQL type ... is unavailable" failures caused by decoding aliases
into nil Go fields.

Issue status updates now discover `WorkItemUpdateInput.statusWidget`, unwrap the
actual nested GraphQL input type, and introspect that exact input object before
building the mutation. The runtime no longer falls back to an unrelated legacy
`StatusInput`, which could select `statusId` even when the actual
`WorkItemWidgetStatusInput` accepts `status`.

`workItemCreate` itself still never sends `statusWidget`; an explicit issue
status is applied only by the post-create minimal update.


### Doctor debug mode

Doctor can now emit the same wire-level GitLab GraphQL trace used by the TUI:

```bash
portfolio doctor --remote gitlab-main --debug
portfolio doctor --remote gitlab-main --full --debug
```

Debug output is written to stderr so normal human or `--json` Doctor output on
stdout remains usable. Each request includes the GraphQL payload and each
response carries the same wire trace information; authentication headers are
never logged.


### Direct imports in the TUI

The TUI now exposes both discovery-oriented and individual imports:

```text
i   browse remote items
I   import by reference
```

`I` is contextual to the current view:

- **Issues**: enter the GitLab IID and choose a mapped local project through the
  searchable project picker.
- **Epics**: enter the GitLab IID and choose whether descendants are imported;
  recursive import remains the default.
- **Milestones**: enter the group milestone IID directly.
- **Projects**: enter a GitLab project path with the same cached whole-path
  completion used by Project create/edit forms.

The existing import backend is reused for both browser and direct modes, so
remote mapping, update behavior, descendant import and local persistence do not
have separate implementations.


### Group issue import listing

The Issues import browser no longer uses `group.workItems(types: [ISSUE])`.
That group Work Item connection is suitable for group-scoped work items such as
epics, but it is not the same surface as GitLab's cross-project group issue
list.

Issues now use GitLab's dedicated REST group issues endpoint
`GET /api/v4/groups/:id/issues`, ordered by creation date and paginated with
GitLab's `X-Next-Page` header. The project path is read from
`references.full` (`group/subgroup/project#IID`) and mapped back to the local
Portfolio project before the row is shown. This avoids relying on GraphQL
`Query.issues(groupFullPath:)` or `Issue.project`, which are not present on all
GitLab schemas. Epics continue to use `group.workItems(types: [EPIC])`.


### Clickable GitLab links in the TUI

GitLab hyperlinks shown in the detail panel are now always built as absolute
URLs before being wrapped in OSC 8. The TUI uses the configured remote base URL
and no longer depends on a `url:` field being present in local Markdown.

Resolution order is:

1. use an absolute `remotes.<remote>.url` returned/persisted by GitLab;
2. for issues, derive `<gitlab-url>/<project-path>/-/issues/<iid>`;
3. for epics, derive `<gitlab-url>/groups/<group-path>/-/epics/<iid>`.

Project links use the same central URL builder and fall back to the active TUI
remote when a project's `gitlab.remote` is empty. This fixes OSC 8 targets that
previously contained only `group/subgroup/project` instead of a full URL.


## Local web server

`portfolio server` exposes the same Markdown portfolio used by the CLI and TUI
through a local HTTP API and an embedded graph UI.

```bash
portfolio server
portfolio server --open
portfolio server --remote gitlab-main --listen 127.0.0.1:8080
portfolio server --no-ui
portfolio server --debug
```

The default listen address is `127.0.0.1:8080`. Binding to a non-loopback
address is rejected unless a bearer token is configured:

```bash
export PORTFOLIO_SERVER_TOKEN='...'
portfolio server \
  --listen 0.0.0.0:8080 \
  --token-env PORTFOLIO_SERVER_TOKEN
```

Static UI assets remain public, but every `/api/` request requires the bearer
token. The embedded browser UI prompts once for that token, keeps it in
`sessionStorage`, and uses authenticated `fetch` both for JSON calls and the
SSE stream.

Browsers cannot drive the API from another site. Unsafe cross-origin requests
are rejected (`403`), request bodies must be sent as `application/json`, and a
server bound to a loopback address only answers requests addressed to
`localhost`, `*.localhost` or a loopback IP (`421` otherwise), which blocks DNS
rebinding. Command-line clients such as `curl` are unaffected.

### HTTP API

The initial server is intentionally read-oriented. Markdown remains the source
of truth and GitLab remains a remote rather than becoming a second application
database.

```text
GET /api/v1/health
GET /api/v1/portfolio

GET /api/v1/projects
GET /api/v1/projects/{id}

GET /api/v1/epics
GET /api/v1/epics/{id}

GET /api/v1/issues
GET /api/v1/issues/{id}

GET /api/v1/milestones
GET /api/v1/milestones/{id}

GET /api/v1/graph

GET /api/v1/search?q=oauth
GET /api/v1/search?q=oauth&kind=issue&project=api&state=open&limit=20
GET /api/v1/search?q=oauth-callback&literal=true

GET /api/v1/events
```

Search queries use SQLite FTS5 syntax. Input that is not valid FTS5 syntax,
such as `oauth-callback` or `c++`, is searched as plain words instead of
failing; `literal=true` always searches the words literally.

`/api/v1/graph` is a projection of the portfolio domain rather than the primary
storage model:

```json
{
  "revision": 12,
  "nodes": [
    {
      "id": "epc_auth",
      "kind": "epic",
      "title": "Authentication",
      "state": "open"
    },
    {
      "id": "iss_oauth",
      "kind": "issue",
      "title": "OAuth callback",
      "project": "api"
    }
  ],
  "edges": [
    {
      "id": "hierarchy:epc_auth:iss_oauth",
      "source": "epc_auth",
      "target": "iss_oauth",
      "kind": "hierarchy"
    }
  ]
}
```

Hierarchy and `depends_on` relations are projected as graph edges. GitLab links
are resolved from the configured remote and project path when a persisted
absolute `webUrl` is not available.

### Live reload and SSE

The server watches the configured issues, epics, projects and milestones
directories. A change reloads the Markdown repositories, rebuilds the shared
`PortfolioIndex`, refreshes the SQLite FTS index, and emits:

```text
event: portfolio.changed
data: {"type":"portfolio.changed","revision":13,...}
```

The browser listens on `/api/v1/events` and refetches the authoritative graph
projection after a revision change. The watcher uses a short filesystem
fingerprint poll by default, controlled with:

```bash
portfolio server --poll-interval 1s
```

This keeps the server dependency-free while preserving the same observable
live-reload contract expected from a native filesystem watcher.

### Shared PortfolioIndex

The server reuses the existing `internal/sync.PortfolioIndex` for the initial
server implementation. This keeps reference resolution shared with the TUI and
sync engine without introducing a package move while the server branch is being
stabilized.

```text
CLI ─┐
TUI ─┼── domain/services ── Markdown repositories
Web ─┘          │
                ├── PortfolioIndex
                └── SQLite FTS
```

### Svelte Flow source

The `web/` directory contains the Svelte 5 / Svelte Flow frontend source.
It consumes `/api/v1/graph`, listens to `/api/v1/events`, filters nodes locally,
shows a detail drawer and opens GitLab URLs returned by the server.

```bash
cd web
npm install
npm run build
```

The Vite build target is `internal/server/static`, which is embedded into the
Go binary with `go:embed`.

A dependency-free prebuilt fallback UI is committed under
`internal/server/static` so `portfolio server` remains usable even when the
frontend toolchain is not installed.


### Multi-select issue and epic import

The TUI issue and epic import browsers support importing several GitLab work
items in one operation:

```text
Space   select/deselect current issue or epic
a       select/deselect all currently visible items
Enter   import/refresh all selected items
/       filter/search
```

Selections are keyed by `project + IID` for issues and by IID for epics.
Selection survives search filters and progressive pagination. If no item is
selected, `Enter` keeps the previous single-item import behavior.

Batch imports run sequentially through one GitLab client/importer instance.
Already imported rows are refreshed (`Update=true`); new rows are imported.
Partial failures do not roll back successful imports: the TUI reports how many
succeeded and how many failed, then reloads the local portfolio.


### Sync baseline after GitLab import

A successful GitLab import or refresh now records the corresponding three-way
sync baseline immediately in `.portfolio/sync/<remote>.json`.

For every imported issue/epic, the snapshot stores both sides independently:

```text
Checksum          local Markdown state immediately after import
RemoteChecksum    GitLab managed state returned by the import request
RemoteUpdatedAt   GitLab updatedAt
RemoteID/IID      existing remote mapping
```

Therefore, after:

```text
GitLab -> import -> Markdown + baseline
                     |
                     +-- local edit
```

a later sync can distinguish the change correctly:

```text
local changed + remote unchanged  -> UPDATE GitLab
local unchanged + remote changed  -> PULL
both changed                       -> CONFLICT
neither changed                    -> NOOP
```

The importer records baselines for creates, refreshes, automatically imported
parent epics, recursive descendants, and automatically imported milestones.
A skipped existing item (`Update=false`) is deliberately **not** baselined,
because its local contents may already differ from GitLab.

This preserves the conservative rule for genuinely unknown historical state:
unknown baseline + differing local/remote state remains a conflict.


### Full issue/epic details from graph nodes

The graph projection is used only for topology and lightweight node metadata.
Clicking an issue or epic now loads the authoritative full work item:

```text
issue node -> GET /api/v1/issues/{id}
epic node  -> GET /api/v1/epics/{id}
```

The detail drawer therefore receives the Markdown body plus state/status,
project, parent, milestone, labels, assignees, dependencies and GitLab remote
mapping. The graph no longer needs to be the source of truth for detail
content. If the item has no Markdown body, the drawer explicitly displays
`No Markdown content.` rather than silently showing an empty area.


## Server V2: write API, sync and GitLab imports

The embedded server is no longer read-only. CLI, TUI and HTTP now share the
same application services and Markdown repositories for local mutations.

### Local mutations

```text
POST  /api/v1/issues
PATCH /api/v1/issues/{id}

POST  /api/v1/epics
PATCH /api/v1/epics/{id}

POST  /api/v1/projects
PATCH /api/v1/projects/{id}
```

Example:

```bash
curl -X PATCH http://127.0.0.1:8080/api/v1/issues/iss_oauth \
  -H 'Content-Type: application/json' \
  -H 'If-Match: "12"' \
  -d '{
    "status": "In progress",
    "description": "Updated from the web API",
    "labels": ["backend", "oauth"]
  }'
```

Every read response carries:

```text
ETag: "<portfolio revision>"
X-Portfolio-Revision: <portfolio revision>
```

`If-Match` is optional for compatibility, but when supplied it enables
optimistic concurrency. A stale revision returns HTTP `409` and the current
revision instead of overwriting a Markdown edit made in another client.

Successful mutations reload the shared read model, rebuild the FTS index,
advance the filesystem watcher baseline, and publish both a precise SSE event
(`issue.updated`, `epic.created`, `project.updated`, etc.) and the generic
`portfolio.changed` fallback event.

### Three-way sync over HTTP

```text
POST /api/v1/sync/plan
POST /api/v1/sync/apply
```

A plan reuses the existing three-way sync engine and returns the same actions
as the CLI/TUI:

```text
create
update
pull
conflict
blocked
close
noop
```

Example:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/sync/plan \
  -H 'Content-Type: application/json' \
  -d '{"remote":"gitlab-main"}'
```

`sync/apply` is asynchronous because GitLab reconciliation can be long-running:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/sync/apply \
  -H 'Content-Type: application/json' \
  -H 'If-Match: "12"' \
  -d '{
    "remote": "gitlab-main",
    "conflictPolicy": "fail",
    "itemIds": ["iss_oauth"]
  }'
```

The response is HTTP `202` with an operation ID. Conflict policy supports
`fail`, `local`, and `remote`, plus per-item overrides.

### Asynchronous operations

```text
GET /api/v1/operations
GET /api/v1/operations/{id}
```

Operations expose:

```json
{
  "id": "op_...",
  "kind": "sync.apply",
  "status": "running",
  "progress": 3,
  "total": 12,
  "message": "Applying synchronization to GitLab"
}
```

The in-memory operation registry retains the 200 most recent operations. SSE
also publishes:

```text
operation.queued
operation.started
operation.progress
operation.completed
operation.failed
```

### GitLab discovery and batch import

```text
GET  /api/v1/remotes/{remote}/issues
GET  /api/v1/remotes/{remote}/epics

POST /api/v1/import/issues
POST /api/v1/import/epics
```

Issue discovery uses the GitLab group Issues REST endpoint and maps
`references.full` back to local Portfolio projects. Epic discovery continues
to use GitLab Work Items GraphQL.

Multi-issue import example:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/import/issues \
  -H 'Content-Type: application/json' \
  -H 'If-Match: "12"' \
  -d '{
    "remote": "gitlab-main",
    "update": true,
    "items": [
      {"project":"api","iid":"42"},
      {"project":"worker","iid":"17"}
    ]
  }'
```

Imports run as asynchronous operations and reuse the GitLab importer, including
the automatic sync-baseline creation introduced for imported/refreshed work
items.

### Watcher coordination

The server still uses the dependency-free filesystem fingerprint watcher rather
than introducing a new runtime dependency. The watcher is now stateful and is
advanced immediately after server-side writes, preventing an API mutation from
being detected a second time on the next polling cycle.

External editor changes still trigger:

```text
filesystem change
  -> read-model reload
  -> FTS rebuild
  -> revision++
  -> portfolio.changed
```

### OpenAPI

The current HTTP surface is published at:

```text
GET /openapi.json
```

The document includes the read API, CRUD mutations, sync, imports and
asynchronous operations. This keeps the server build dependency-free; a future
Huma migration can replace the hand-maintained document without changing the
public routes.

### Embedded Web UI

The embedded UI and the Svelte/Svelte Flow source now expose **Sync plan** and
**Operations** controls. Sync plan renders the three-way actions in the detail
drawer and can start an apply operation using the portfolio revision returned
by the plan.


### Milestones web view

The server UI now has two primary views:

```text
Portfolio | Milestones
```

The Milestones view uses:

```text
GET /api/v1/milestones-view
GET /api/v1/milestones/{id}/view
```

Each milestone card shows state, start/due dates, completion percentage,
open/closed item counts, and epic/issue counts. Progress is computed from the
local Markdown work items attached to the milestone.

Opening a milestone displays its description and all linked epics/issues.
Clicking one of those work items opens the same full-content drawer used by the
Portfolio graph, including the direct Markdown re-read and GitLab fallback.

Milestones are ordered with open milestones first, then by due date.
The milestone search filters by title, state, start date and due date.


### Node click / detail loading

The embedded SVG viewer must not capture pointers that start on a graph node.
The canvas pan handler now ignores `.node` pointer-down events so the node
`click` handler can call:

```text
GET /api/v1/issues/{id}
GET /api/v1/epics/{id}
```

The canvas close handler also ignores node-originated clicks.

For the Svelte Flow source, `nodeClickDistance=8` and `nodeDragThreshold=4`
make click recognition tolerant to small pointer movement while retaining
draggable nodes.


### Rendered Markdown in work-item details

Issue, epic and milestone descriptions are now rendered as Markdown in the web
drawer instead of being displayed as raw text.

The dependency-free renderer supports the constructs used most commonly in
GitLab content:

```text
# headings
**bold** / *italic* / ~~strikethrough~~
`inline code`
``` fenced code blocks
> blockquotes
- unordered lists
1. ordered lists
- [x] task lists
[links](https://...)
![images](https://...)
horizontal rules
GitLab-style tables
```

Raw HTML is escaped rather than executed. Link and image targets are restricted
to HTTP(S), mailto and relative/anchor URLs, so Markdown content cannot inject a
`javascript:` link into the UI.

The renderer is present in both the embedded fallback UI and the Svelte source.
The detail drawer is also wider on desktop so code blocks and tables remain
readable.


## Server manage UI

The web server now exposes the local Markdown portfolio as an editable
application rather than a read-only viewer.

### Edit issue / epic

Opening an issue or epic shows an **Edit** action. The edit form supports:

```text
title
state
status (issues)
project (issues)
parent epic
milestone
labels
assignees
depends_on
Markdown description
```

The Markdown editor has an in-place preview using the same safe renderer as the
detail drawer.

The item detail response revision is preserved and sent back with:

```http
If-Match: "<revision>"
```

on `PATCH`. If the Markdown workspace changed after the item was loaded, the
server returns HTTP `409` and the UI reports the concurrent modification
instead of overwriting the newer local file.

### Create issue / epic

The toolbar contains:

```text
+ Create
```

which opens a drawer for creating either an issue or an epic. The form is
backed by the existing:

```text
POST /api/v1/issues
POST /api/v1/epics
```

and also sends the current portfolio revision through `If-Match`.

### GitLab multi-import

The toolbar also contains:

```text
Import GitLab
```

The browser supports:

```text
remote selection
Issues / Epics tabs
local filtering
checkbox multi-selection
Select visible / Clear visible
pagination with Load more
existing-import marker
unmapped-project marker for group issues
```

Issue selection keys use project + IID, so identical IIDs from different
projects cannot collide.

Selected issues are sent to:

```text
POST /api/v1/import/issues
```

and selected epics to:

```text
POST /api/v1/import/epics
```

Imports remain asynchronous operations and reuse the same importer/baseline
logic as the TUI.

A new read-only endpoint:

```text
GET /api/v1/remotes
```

returns safe remote metadata (`name`, `type`, `url`, `groupPath`, `active`) for
the web picker. It deliberately does not expose token environment names or
credentials.


### Issues and Epics operational views

The web navigation now exposes:

```text
Portfolio | Issues | Epics | Milestones
```

`Portfolio` remains the hierarchy/dependency graph. `Issues` and `Epics` are
operational table views backed by the already-loaded `/api/v1/portfolio`
projection, so switching between them does not add another server round trip.

The Issues table includes:

```text
Title
Project
Status
State
Milestone
Labels
Assignees
Updated
```

The Epics table includes the same operational fields except project/status,
which are issue-specific in the local model.

Filters are cumulative:

```text
project        (issues)
status         (issues)
state
milestone
label
assignee
free-text search
```

Every visible column can be sorted by clicking its header. Clicking the active
sort column toggles ascending/descending order. `Updated` defaults to descending
when selected.

Rows are keyboard-focusable and open the same authoritative detail drawer used
by the graph. The drawer therefore preserves full Markdown rendering, edit
support, `If-Match` concurrency and GitLab links.

`+ Create` is contextual: it opens an Epic form while the Epics view is active,
otherwise it defaults to Issue creation.


### Searchable faceted filters for large portfolios

The Issues/Epics views no longer use native dropdowns for high-cardinality
fields.

```text
Project     searchable single-select combobox
Milestone   searchable single-select combobox
Labels      searchable multi-select combobox
Assignee    searchable single-select combobox
Status      compact select (low cardinality)
State       compact select (low cardinality)
```

Each combobox:

```text
- searches locally with no extra HTTP request
- renders at most 20 matches at once
- supports Arrow Up / Arrow Down / Enter / Escape
- shows the number of work items matching each candidate
- keeps the selected value visible even when its current facet count is zero
```

Project results include the GitLab project path. Milestone results include due
date and state when available. `No milestone` and `Unassigned` are first-class
facet values when they exist in the current portfolio.

Facet counts are dynamic: each candidate is counted after applying the global
text search and every other active filter. The implementation aggregates each
facet in one pass over the current work-item set instead of scanning the full
portfolio once per candidate, which keeps the UI usable with hundreds or
thousands of projects/labels.

Labels are multi-select and use **AND semantics**. For example:

```text
Labels = backend + oauth
```

means that a work item must contain both labels. The number shown beside a
candidate label represents the result count that would remain after adding that
label to the current selection.

Milestone references are canonicalized to the local milestone ID before
faceting, so work items that reference the same milestone by ID, slug, or title
do not appear as duplicate filter values.


### Interactive sync conflict reconciliation

The web sync drawer now exposes the three-way reconciliation result instead of
showing conflicts as an opaque list.

For every `conflict` returned by `/api/v1/sync/plan`, the UI displays the
managed fields side by side:

```text
                         LOCAL                    GITLAB
Title                    OAuth v2                 OAuth callback
Labels                   auth, backend            auth, security
Description              rendered Markdown       rendered Markdown
```

Each conflict must be resolved explicitly with one of:

```text
Keep local   -> conflictOverrides[id] = "local"
Take GitLab  -> conflictOverrides[id] = "remote"
```

The apply request remains conservative:

```json
{
  "remote": "gitlab-main",
  "conflictPolicy": "fail",
  "conflictOverrides": {
    "iss_foo": "local",
    "epc_bar": "remote",
    "mil_release": "local"
  }
}
```

`Apply` is disabled while at least one conflict is unresolved. Bulk actions
(`Keep all local`, `Take all GitLab`, `Clear`) are provided for large plans.

The drawer also shows non-conflicting updates/pulls/creates/blocked changes and
allows expanding their field diffs for inspection. Missing-baseline conflicts
remain explicitly resolvable even when the current managed fields happen to be
identical.

Conflict choices are plan-scoped. `Recalculate` fetches a fresh plan and clears
all previous decisions. `If-Match` still protects apply from editor changes
that occur after the plan was calculated; a stale plan returns HTTP 409 and the
UI asks the user to recalculate.


### Imported items in the GitLab browser

The GitLab import browser now distinguishes a new import from an explicit
refresh.

By default, an item returned with:

```json
{"imported": true}
```

remains visible for context but its checkbox is disabled. It is therefore not
included by `Select visible` and cannot accidentally be sent back through the
import endpoint.

The import panel exposes an explicit:

```text
[ ] Refresh imported
```

mode. Enabling it makes already-linked issues/epics selectable and changes the
batch request to `update: true`. With the mode disabled, import requests use
`update: false`.

This keeps the normal import flow conservative while preserving the existing
refresh capability when it is intentionally requested.


## Projects and Milestones CRUD

The server web UI now treats projects and milestones as first-class editable
resources while keeping the local files as the source of truth.

### Projects

Routes:

```text
GET    /api/v1/projects
GET    /api/v1/projects/{id}
POST   /api/v1/projects
PATCH  /api/v1/projects/{id}
DELETE /api/v1/projects/{id}
```

Editable fields:

```text
id (create only)
name
description
GitLab remote
GitLab path
issue template
default labels
default assignees
owners
```

The web navigation contains a dedicated `Projects` view. Clicking a row opens
the project detail drawer with `Edit` and `Delete` actions.

Project deletion is protected: a project referenced by one or more issues
returns HTTP 409 and must first have those issues moved or deleted. A project ID
is stable and is not editable after creation.

### Milestones

Routes:

```text
GET    /api/v1/milestones
GET    /api/v1/milestones/{id}
POST   /api/v1/milestones
PATCH  /api/v1/milestones/{id}
DELETE /api/v1/milestones/{id}
```

Editable fields:

```text
title
slug
state (active / closed)
start date
due date
description Markdown
```

A missing slug is generated from the title. Date values use `YYYY-MM-DD`, and
the API rejects a due date earlier than the start date.

Changing a milestone slug renames its Markdown file. Work items still using the
old slug/title are normalized to the milestone stable ID so the rename cannot
break references.

Milestone deletion is protected while any epic or issue references it and
returns HTTP 409 in that case.

Both project and milestone mutations use the current portfolio revision through
`If-Match`; stale browser edits therefore cannot silently overwrite newer local
Markdown/YAML changes.

The toolbar `+ Create` is contextual:

```text
Issues      -> Create issue
Epics       -> Create epic
Projects    -> Create project
Milestones  -> Create milestone
```

## Portfolio Board

The server web UI now exposes a milestone-oriented Kanban board:

```text
Portfolio | Board | Issues | Epics | Projects | Milestones
```

The Board follows the same semantics as the TUI board:

```text
- one selected milestone at a time
- issues only (epics remain contextual metadata on cards)
- empty issue status => "To do"
- GitLab allowed work-item statuses first
- fallback columns: To do / In progress / Done / Won't do / Duplicate
- unknown local statuses are retained as additional columns
```

The milestone picker is searchable and shows the issue count for each milestone,
so the board remains usable with a large milestone catalog.

Cards display project, parent epic, labels and assignees. Clicking a card opens
the existing authoritative issue drawer.

### Drag and drop

Issue cards can be moved between columns. A drop performs only a local Markdown
mutation through the existing optimistic-concurrency endpoint:

```http
PATCH /api/v1/issues/{id}
If-Match: "<portfolio revision>"
Content-Type: application/json

{"status":"In progress"}
```

The Board deliberately does **not** update GitLab directly. Markdown remains the
source of truth; the normal Sync plan then exposes the local status change and
pushes it to GitLab when applied.

A stale drag receives HTTP 409 rather than overwriting a concurrent local edit.

### Status discovery

The server exposes:

```text
GET /api/v1/remotes/{remote}/statuses
```

which reads GitLab `workItemAllowedStatuses`. The response is merged with the
stable fallback statuses. Unknown local statuses are added only when they occur
on an issue in the selected milestone, matching the TUI board and avoiding
irrelevant empty columns from other milestones. If GitLab status discovery is
unavailable, the board stays functional with fallback/local columns and
displays a warning.

`+ Create` while the Board is active creates an issue with the selected
milestone pre-filled.


## GitLab project and milestone import

The web GitLab import browser now exposes four resource tabs:

```text
Issues | Epics | Projects | Milestones
```

### Projects

Projects are discovered recursively below the configured GitLab group using:

```text
GET /api/v1/remotes/{remote}/projects
```

The endpoint is paginated and uses GitLab's group-project REST API with
`include_subgroups=true`.

Selected projects are imported asynchronously through:

```text
POST /api/v1/import/projects
```

A new local project gets a stable local ID derived from the GitLab project
path. Local ID collisions are resolved with a deterministic GitLab-ID suffix.
The import stores:

```yaml
gitlab:
  remote: gitlab-main
  path: group/subgroup/project
```

A refresh updates the GitLab-derived name, description and mapping while
preserving local project defaults, owners, issue template, labels and
assignees.

Already-mapped projects are marked `imported` and are not selectable unless
`Refresh imported` is enabled.

### Milestones

Group milestones are browsed through:

```text
GET /api/v1/remotes/{remote}/milestones
```

and imported asynchronously with:

```text
POST /api/v1/import/milestones
```

The imported milestone keeps its stable local ID and records the GitLab
`id`, `iid`, reference and URL in `remotes`.

After every new milestone import or explicit refresh, the server immediately
calls `RecordImportedMilestone`, establishing the three-way-sync baseline.
This preserves the existing rule that an import represents an accepted common
state between local Markdown and GitLab.

Already-linked milestones are disabled by default in the browser. Enabling
`Refresh imported` makes them selectable and sends `update: true`.

Both project and milestone browsers support:

```text
search
multi-select
Select visible
pagination / Load more
imported markers
explicit refresh mode
asynchronous operation progress
If-Match revision protection
```


## Recursive collection import and membership synchronization

Projects and milestones are now synchronized as **tracked collections**, in
addition to their own object fields.

### Recursive import

Project and milestone import requests accept:

```json
{
  "importIssues": true,
  "refreshIssues": true,
  "includeClosedIssues": false
}
```

The defaults are:

```text
Import issues             true
Refresh existing issues   true
Include closed issues     false
```

Importing a project therefore performs:

```text
GitLab project
    ↓
create/refresh local project mapping
    ↓
discover project issues
    ↓
GitLabImporter.ImportIssue(...)
    ↓
Markdown issue + parent epic/milestone when required
    ↓
work-item baseline
    ↓
project collection baseline
```

Importing a milestone follows the same path, but issue discovery spans the
configured GitLab group and filters by the group milestone. If one of those
issues belongs to a GitLab project that has no local mapping yet, the import
creates that local project mapping automatically before reusing the normal
issue importer.

The issue importer remains the only implementation that writes imported issue
state, so parent epics, labels, assignees, milestones, stable local IDs and
three-way work-item baselines retain the same semantics as direct issue import.

### Tracked collection snapshot

The existing file:

```text
.portfolio/sync/<remote>.json
```

now contains a backward-compatible `collections` section:

```json
{
  "collections": {
    "project:api": {
      "kind": "project",
      "localId": "api",
      "remotePath": "platform/api",
      "members": [
        {
          "kind": "issue",
          "iid": "42",
          "projectPath": "platform/api"
        }
      ]
    },
    "milestone:mil_release": {
      "kind": "milestone",
      "localId": "mil_release",
      "remoteId": "123",
      "members": []
    },
    "epic:epic_platform": {
      "kind": "epic",
      "localId": "epic_platform",
      "remoteId": "gid://gitlab/WorkItem/456",
      "members": [
        {
          "kind": "issue",
          "iid": "71",
          "projectPath": "platform/api",
          "parentRemoteId": "gid://gitlab/WorkItem/456"
        }
      ]
    }
  }
}
```

Issue membership identity deliberately uses:

```text
projectPath + IID
```

instead of GitLab's REST numeric issue ID or GraphQL WorkItem global ID. This
bridges the two APIs without confusing different GitLab identifier types.
Epic members use their GraphQL WorkItem global ID. Epic collections also keep
each member's remote parent ID so moves within the recursive tree are detected.

### Sync discovery

Online `POST /api/v1/sync/plan` now returns:

```json
{
  "collections": [
    {
      "action": "import",
      "collectionKind": "milestone",
      "collectionTitle": "Release 2.0",
      "member": {
        "iid": "71",
        "projectPath": "platform/api",
        "title": "New endpoint"
      }
    }
  ]
}
```

Collection actions are:

```text
import
  A new remote issue is not present locally. Sync apply imports it through the
  normal GitLab issue importer.

remote_membership
  The issue already exists locally but its milestone membership changed
  remotely. The ordinary work-item three-way reconciliation handles the
  milestone field.

missing_remote
  A baseline member is no longer returned by the collection. For milestones
  the ordinary issue sync reconciles the milestone field; for projects this is
  reported as lifecycle/discovery information because GitLab project
  membership is not a normal editable issue field.

blocked
  An issue discovered below a tracked epic belongs to a GitLab project that is
  not mapped locally. The safe members are accepted, but the blocked issue is
  omitted from the baseline and proposed again after the project is mapped.
```

The interactive sync drawer has a dedicated `Tracked collections` section for
these changes.

During `sync apply`, collection imports run first. The work-item list is then
re-read from Markdown and passed to the existing `Applier`, so newly discovered
issues participate in the same operation. Collection baselines advance only
after work-item/milestone synchronization succeeds.

### Closed issue semantics

When `includeClosedIssues=false`, new closed issues are not discovered as new
collection members. However a previously tracked open issue remains tracked
after it closes. The reconciliation read therefore includes closed GitLab
issues internally and filters only *new* closed members. This prevents a normal
open → closed transition from being misreported as a project/milestone removal.

### Existing imports from older versions

Collection tracking is established when a project or milestone is imported
with this version. Existing objects imported by older versions can be seeded by
opening the GitLab import browser, enabling `Refresh imported`, and refreshing
the relevant projects/milestones once.

### CLI and TUI collection refresh

Tracked collection discovery is shared by the server, CLI and TUI.

Refresh one project and its GitLab issues:

```bash
portfolio project refresh platform-api
portfolio project refresh platform-api --dry-run
portfolio project refresh platform-api --conflict=remote
```

Refresh one global milestone and the issues currently attached to it in GitLab:

```bash
portfolio milestone refresh 2026-q3
portfolio milestone refresh 2026-q3 --dry-run
```

Refresh an epic and recursively discover every child epic and issue:

```bash
portfolio epic refresh platform-modernization
portfolio epic refresh platform-modernization --dry-run
```

A recursive epic import automatically establishes this tracked collection.
Moving a descendant inside the tree is detected through its remote parent. A
work item removed from the tree is reported but never deleted locally.

The targeted refresh also works for projects, milestones, and epics imported before tracked
collections existed. In that case Portfolio derives an initial baseline from
already-linked local issues, discovers remote-only members, imports them through
the normal GitLab issue importer, reconciles all current collection members,
and records the collection baseline only after synchronization succeeds.

`portfolio sync plan` now includes tracked collection membership changes, and a
normal `portfolio sync apply` imports newly discovered collection members before
running the work-item applier. `sync apply --id ...` remains item-scoped and does
not implicitly import unrelated collection members.

In the TUI, select a **Project**, **Milestone**, or **Epic** row and press `u`
to refresh its issues or recursive descendants. The Sync view also includes collection membership changes;
`S` applies those together with the normal work-item/milestone synchronization.

### Svelte form autocompletion

The Svelte create/edit forms use a shared completion catalog exposed by:

```text
GET /api/v1/completions
```

Every option separates presentation/search metadata from the canonical value:

```json
{
  "label": "John Smith",
  "value": "jsmith",
  "description": "@jsmith",
  "searchText": "John Smith jsmith"
}
```

The UI therefore searches on human-friendly labels while persisting the same
IDs/usernames/labels used by the TUI and Markdown model. Completion is enabled
for projects, parent epics, milestones, labels, assignees/default assignees,
owners, dependencies, templates, GitLab project paths and issue statuses. Labels, user
names, GitLab paths and statuses still accept custom text so the completion
catalog remains advisory where the TUI also allows free-form input.

`web/src/CompletionCombobox.svelte` supports single and multi-select modes,
keyboard navigation (Up/Down/Enter/Escape), removable chips, custom values and
search over `label`, `value`, `description` and `searchText`.

The committed `internal/server/static` directory remains the dependency-free
fallback. Run `make build-all` (or `make web-build` before `make build`) to
compile the Svelte source into the embedded server UI.
