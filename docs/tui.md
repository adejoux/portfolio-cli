# Terminal UI

```bash
portfolio tui
portfolio tui --remote gitlab-main     # when several remotes are configured
portfolio tui --theme light            # default: dark
portfolio tui --markdown plain         # default: glamour
```

Press `?` or `F1` at any time for the shortcuts of the current screen; type to
filter them, `Tab` to see all of them.

## Views

| Key | View | Contents |
|---|---|---|
| `1` | Portfolio | Full epic and issue hierarchy |
| `2` | Epics | Epic hierarchy; `v` opens the issues of an epic |
| `3` | Issues | Flat list, most recently updated first |
| `4` | Milestones | Milestones with their work items |
| `5` | Projects | Projects with their issues |
| `6` | Sync | Changes, conflicts and blocked items |
| `7` | Board | Columns by status; `Tab` switches issues and epics |

Each view keeps its cursor, search and filters. Below 80 columns the list and
the details use one pane.

## Shortcuts

| Key | Action |
|---|---|
| `j` / `k`, arrows | Move |
| `g` / `G` | First / last row |
| `h` / `l` | Collapse / expand, or change column on the board |
| `Enter` / `Esc` | Open / close the details |
| `Ctrl+D` / `Ctrl+U` | Scroll the details |
| `/` | Search |
| `f` / `F` | Edit / clear filters |
| `n` | Create, with values taken from the selected row |
| `N` | On Milestones and Projects: create an issue in the selected one |
| `e` / `E` | Edit the fields / open the file in `$VISUAL` or `$EDITOR` |
| `D` | Delete the selected issue, epic or milestone ([effects](cli.md#delete-and-unlink)) |
| `o` | Open in the browser |
| `r` | Reload local files |
| `i` / `I` | Browse GitLab to import / import by reference |
| `u` | On Projects, Milestones and Epics: refresh from GitLab |
| `R` | On Milestones: [release notes](release-notes.md) |
| `Ctrl+Y` | Draft an epic description from its issues ([LLM](llm.md)) |
| `s` / `S` | Build the sync plan / review and apply it |
| `q` | Quit |

On the board, `H` and `L` move the selected card to the previous or next
status. This edits the local file; GitLab changes at the next sync.

## Sync view

| Key | Action |
|---|---|
| `Enter` / `d` | Show the differences |
| `Space` / `A` / `x` | Select / select all / clear |
| `l` / `r` | Local wins / GitLab wins, for the selection |
| `a` | Apply the selection, or the current item |
| `S` | Review and apply everything that is ready |
| `m` | Edit a blocked item to fix its milestone |
| `D` | Detach the blocked parent or milestone |
| `X` | Delete or unlink an item missing from GitLab |
| `R` | Plan with a full verification |
| `p` | Show the progress of a sync running in the background |

Unresolved conflicts and blocked items are skipped and stay in the plan.
See [Synchronization](sync.md).

## Filters

In the filter panel, `h` / `l` changes facet, `j` / `k` moves, `Space` toggles
a value, `x` clears the facet, `c` clears everything, `Enter` applies and `Esc`
cancels.

Facets combine with AND, values of one facet with OR. Labels are the
exception: an item must have all of them, unless you press `o` to match any.
Search combines with the filters and ranks flat lists by relevance.

## Forms

`Tab` and `Shift+Tab` change field, `Ctrl+S` saves, `Ctrl+G` opens the LLM
assistant. Projects, parent epics and milestones open a searchable picker with
`Enter`. Labels, assignees and GitLab paths complete as you type; `Tab` or
`Enter` accepts a suggestion.

Forms do not edit descriptions by hand: use `E`.

## Import browser

| Key | Action |
|---|---|
| `Space` / `a` | Select / select all visible (issues and epics) |
| `Enter` | Import, or refresh items already linked (`✓`) |
| `/` / `f` / `F` | Search / filter / clear filters |
| `n` | Show only items not imported yet |
| `g` | Change grouping (issues and epics) |
| `c` | Epics: include descendants or not |
| `m` | Load more; scrolling to the end does it too |
| `d` | Details |

The list of GitLab projects is cached for 24 hours in
`.portfolio/cache/gitlab-projects/`; `r` reloads it.
