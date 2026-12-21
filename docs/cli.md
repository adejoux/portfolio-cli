# Command line

Commands that take an item accept its stable ID or slug; many also accept its
exact title. Run `portfolio <command> --help` for all flags.

Only `sync`, `import`, `refresh`, `doctor`, `epic template --remote` and the
optional LLM features contact a remote service. Everything else works offline.

## Issues and epics

```bash
portfolio issue create --title "Implement state manager" \
  --project platform-api --parent platform-roadmap --weight 5 --edit
portfolio epic create --title "Platform roadmap"

portfolio issue list
portfolio issue list --epic platform-roadmap   # same as: epic issues platform-roadmap
portfolio issue show implement-state-manager
portfolio issue edit implement-state-manager
portfolio issue rename implement-state-manager "New title"
portfolio issue close implement-state-manager
```

`edit` and `--edit` open the file in `$VISUAL`, then `$EDITOR`. Values with
arguments such as `code --wait` work.

Two items may have the same title: the second file name ends with the start of
its ID. `--parent` must designate an existing epic, by ID, slug or exact title,
and is stored as its ID.

Renaming keeps the ID, moves the file to the new slug and rewrites references
that used the old slug.

### Delete and unlink

```bash
portfolio issue delete iss_1a2b          # list the effects
portfolio issue delete iss_1a2b --yes    # delete
portfolio issue unlink iss_1a2b gitlab-main
```

Deleting moves the file to `.portfolio/trash`, detaches the children and
removes the item from other items' `depends_on`. The GitLab item is kept. To
restore an item, move its file back.

`unlink` keeps the file and forgets the GitLab mapping; the next sync creates
the item again in GitLab.

## Many epics in Excel

`epic template` writes an Excel file to fill in, one row per epic:

```bash
portfolio epic template                                      # epics.xlsx
portfolio epic template --remote gitlab-main -o q3.xlsx
```

Each epic has a title and, optionally, one parent, a milestone, up to three
labels, an assignee, a weight and a description. Drop-down lists offer the open
epics, active milestones, labels and known users. The *Help* sheet explains
each column.

Epics can only use labels of the GitLab group. With `--remote`, the list is
read from GitLab. Without it, the command stays offline and offers the labels
already used in the portfolio, which may include project labels that GitLab
refuses on an epic.

An existing file is only replaced with `--force`.

## Templates

Templates are Markdown files in the configured template folders, rendered with
Go `text/template`:

```markdown
# {{ .Title }}

Project: {{ .Project }}

## Objective

<!-- Describe the expected result. -->
```

Available fields are `.Title`, `.Project`, `.Parent` and `.Item` (the complete
work item). Choose one with `--template`. A non-empty `--description` replaces
the template body.

`portfolio init` writes the starter templates `issues/feature.md` and
`epics/product.md`; edit them freely. To create items without a template, set
`issue_default` and `epic_default` to an empty string.

## Projects

```bash
portfolio project create --name "Platform API" \
  --gitlab-path acme/platform/api --remote gitlab-main \
  --issue-template feature --label platform --owner alain
portfolio project list
portfolio project show platform-api
portfolio project edit platform-api
portfolio project rename platform-api "Platform Services API"
portfolio project delete platform-api
```

New issues take the default labels and template of their project. Deletion is
refused while work items use the project, unless you pass `--force`.

## Milestones

Milestones are global, like epics, and synchronize with GitLab group
milestones. An issue can only use one in GitLab if its project is under the
remote's `group_path`.

```bash
portfolio milestone create --title "2026 Q3" --start-date 2026-07-01 --due-date 2026-09-30
portfolio milestone list
portfolio milestone rename 2026-q3 "Q3 2026"
portfolio milestone close q3-2026
portfolio milestone reopen q3-2026
portfolio issue create --title "Tracing" --project platform-api --milestone q3-2026
```

```bash
portfolio milestone delete q3-2026           # refused while work items use it
portfolio milestone delete q3-2026 --force   # detach it from them, then delete
```

The file moves to `.portfolio/trash`, the GitLab milestone is kept, and the
next sync does not recreate it. See also [release notes](release-notes.md).

## Check the portfolio

```bash
portfolio validate   # required fields, references, parent cycles
portfolio status     # counts and unsynchronized items
```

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
