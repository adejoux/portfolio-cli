# Portfolio CLI

Offline-first manager for GitLab epics, issues and milestones. Your portfolio
is a folder of Markdown and YAML files; GitLab is a remote you synchronize
with when you choose to.

- **Local first**: create, edit, search and render without a network.
- **Three-way sync**: changes flow both ways, and real conflicts are reported
  instead of overwritten.
- **Three interfaces, one engine**: a CLI, a terminal UI and a local web UI
  with an HTTP API.
- **Optional LLM help**: draft work items and write milestone release notes
  with any OpenAI-compatible endpoint.

## Install

Requires Go 1.26 or newer.

```bash
go install github.com/adejoux/portfolio-cli/cmd/portfolio@latest
```

Or build from a checkout; the binary is written to `bin/portfolio`:

```bash
make build
```

## Quick start

Create a portfolio in an empty folder:

```bash
portfolio init
```

`init` writes `portfolio.yaml` and the folders, but no templates. Copy the
examples from a checkout of this repository, or write your own
([template format](docs/cli.md#templates)):

```bash
cp -r /path/to/portfolio-cli/examples/templates .
```

Create a project, an epic and an issue, then look at the result:

```bash
portfolio project create --name "Platform API" --gitlab-path acme/platform/api --remote gitlab-main
portfolio epic create --title "Platform roadmap"
portfolio issue create --title "Implement state manager" \
  --project platform-api --parent platform-roadmap --edit

portfolio validate
portfolio tui        # terminal UI
portfolio server --open   # web UI on http://127.0.0.1:8080
```

## Connect to GitLab

Set `url` and `group_path` of the remote in `portfolio.yaml`
([configuration](docs/configuration.md)), export a token, then check the setup:

```bash
export GITLAB_TOKEN=glpat-...
portfolio doctor --remote gitlab-main
```

Bring in existing work, or push what you wrote:

```bash
portfolio import epic --remote gitlab-main --iid 42   # with its descendants
portfolio sync plan --remote gitlab-main              # preview, changes nothing
portfolio sync apply --remote gitlab-main
```

Epics and milestones live in the GitLab group `group_path`; each issue lives
in the GitLab project of its local project.

## Files

```text
portfolio.yaml            configuration
portfolio/issues/         one Markdown file per issue
portfolio/epics/          one Markdown file per epic
portfolio/milestones/     one Markdown file per milestone
portfolio/projects/       one YAML file per project
portfolio/release-notes/  generated release notes
templates/                issue and epic templates
.portfolio/               sync baselines, search index, caches, trash, logs
```

The Markdown and YAML files are the source of truth. In `.portfolio/`, the
search index and the caches can be rebuilt. Keep `.portfolio/sync/`: without
its baselines, items that differ from GitLab are reported as conflicts.

## Documentation

| Guide | Contents |
|---|---|
| [Configuration](docs/configuration.md) | `portfolio.yaml`, project files, work item fields |
| [CLI](docs/cli.md) | Work items, projects, milestones, templates, rendering, search |
| [Import](docs/import.md) | GitLab and file imports, tracked collections |
| [Synchronization](docs/sync.md) | Plan, apply, conflicts, blocked items, verification |
| [Terminal UI](docs/tui.md) | Views, shortcuts, filters, forms |
| [Server](docs/server.md) | Web UI, security, HTTP API |
| [LLM assistant](docs/llm.md) | Drafting, AGENTS.md context |
| [Release notes](docs/release-notes.md) | Milestone notes for the team and for customers |
| [Troubleshooting](docs/troubleshooting.md) | `doctor`, debug traces, logs |
| [Architecture](docs/architecture.md) | Packages and design decisions, for contributors |

`portfolio <command> --help` lists every flag.

## Development

```bash
make test         # go test -race ./...
make lint         # gofmt, go vet, staticcheck
make web-install  # once, before the first web build
make web-build    # after changing web/, then commit internal/server/static
```

CI runs these checks, plus `make vuln` and `npm run check`. See
[AGENTS.md](AGENTS.md) for the repository rules.

## License

[MIT](LICENSE)
