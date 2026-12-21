# Import

An import writes GitLab objects as local files, with their mapping and their
sync baseline. Later local edits are then recognized as local changes rather
than conflicts.

## From GitLab

```bash
portfolio import project   --remote gitlab-main --path group/project
portfolio import issue     --remote gitlab-main --project platform-api --iid 123
portfolio import epic      --remote gitlab-main --iid 42
portfolio import milestone --remote gitlab-main --list
portfolio import milestone --remote gitlab-main --iid 7
```

- `--dry-run` previews; `--update` refreshes an item that is already linked.
- Missing parent epics and milestones are imported with the item.
- An epic is imported with its child epics and issues. `--children=false`
  imports the epic alone. Child issues must belong to a GitLab project mapped
  by a local project.
- `import project` creates the local project definition. To bring in its
  issues too, run `portfolio project refresh` afterwards, or import it from
  the [web UI](server.md#web-ui).

The TUI (`i`) and the web UI let you browse GitLab and import several items at
once.

## Tracked collections

Projects, milestones and epics are tracked collections: Portfolio remembers
which GitLab items belong to them, so a sync can report new or moved members.

```bash
portfolio project refresh platform-api
portfolio milestone refresh 2026-q3 --dry-run
portfolio epic refresh platform-modernization --conflict=remote
```

`refresh` discovers new members, imports them and reconciles the known ones.
It also starts tracking an object that was imported before collections
existed. In the TUI, press `u`.

`sync plan` reports these membership changes, and `sync apply` imports new
members first. `sync apply --id` stays limited to the chosen items.

| Change | Meaning |
|---|---|
| `import` | New GitLab issue, not present locally. |
| `remote_membership` | Known issue whose membership changed in GitLab. |
| `missing_remote` | Member no longer returned by the collection. Reported, never deleted locally. |
| `blocked` | The issue belongs to a GitLab project with no local mapping. Offered again once the project is mapped. |

New closed issues are ignored unless you ask for them (`--include-closed` on
project and milestone refresh). An issue that was tracked while open stays
tracked after it closes.

## Import a YAML or JSON file

Import a portable YAML or JSON export into local Markdown files:

```bash
portfolio import file \
  --file examples/import/gitlab-export.yaml \
  --project platform-api \
  --remote gitlab-main \
  --dry-run
```

Apply the import by removing `--dry-run`:

```bash
portfolio import file \
  --file examples/import/gitlab-export.yaml \
  --project platform-api \
  --remote gitlab-main
```

Items already mapped to the same remote ID are skipped. Use `--update` to refresh their managed fields from the import document:

```bash
portfolio import file --file export.yaml --remote gitlab-main --update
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
