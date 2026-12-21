# Configuration

Portfolio reads `portfolio.yaml` in the current folder, or the file given with
`--config`. Relative storage paths start from `storage.root`, itself relative
to the configuration file.

```yaml
version: 1

storage:
  root: .
  issues_dir: portfolio/issues
  epics_dir: portfolio/epics
  projects_dir: portfolio/projects
  milestones_dir: portfolio/milestones
  release_notes_dir: portfolio/release-notes

templates:
  issues_dir: templates/issues
  epics_dir: templates/epics
  issue_default: feature
  epic_default: product

remotes:
  gitlab-main:
    type: gitlab
    url: https://gitlab.example.com
    token_env: GITLAB_TOKEN
    group_path: acme/portfolio
    full_verification_interval: 24h

sync:
  dormant_after: 180d
```

| Key | Meaning |
|---|---|
| `templates.*_default` | Template used without `--template`. Empty: no template. |
| `remotes.<name>.token_env` | Environment variable holding the token. The token itself is never stored. |
| `remotes.<name>.group_path` | GitLab group that holds epics and milestones. |
| `remotes.<name>.full_verification_interval` | See [full verification](sync.md#full-verification-interval). Default `24h`. |
| `sync.dormant_after` | See [dormant items](sync.md#dormant-items). Off by default. |
| `llm`, `authoring` | See [LLM assistant](llm.md). |
| `release_notes` | See [release notes](release-notes.md). |

With several remotes, select one with `--remote`.

## Projects

A project is a YAML file in `projects_dir`:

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

The ID never changes, even when the project is renamed. `gitlab.path` is the
GitLab project where its issues are created. A project may also have an
`authoring` section, described in [LLM assistant](llm.md#agentsmd-context).

## Work items

Issues and epics are Markdown files with YAML front matter. The body is the
description:

```yaml
---
id: iss_0123456789abcdef
slug: implement-tracing
kind: issue
title: Implement tracing
project: platform-api           # issues only, required
state: open                     # open or closed
status: In progress             # GitLab work item status
weight: 5                       # optional, zero or greater
parent: epc_0123456789abcdef    # parent epic
milestone: mil_0123456789abcdef
labels: [backend]
assignees: [alain]              # GitLab usernames
depends_on: [iss_fedcba9876543210]
---
```

- IDs are generated and stable. `parent` and `milestone` also accept a slug or
  an exact title, but IDs survive renames.
- Epics are global to the portfolio and have no `project`.
- Removing `weight` clears it in GitLab at the next sync.
- `remotes` holds the GitLab mapping. It is managed by import and sync.
