# Synchronization

Sync compares three states of each linked item: the last baseline, the local
file and GitLab.

| Local | GitLab | Result |
|---|---|---|
| changed | unchanged | update GitLab |
| unchanged | changed | pull into the local file |
| changed | changed | conflict |
| unchanged | unchanged | nothing to do |

```bash
portfolio sync status
portfolio sync plan --remote gitlab-main             # contacts GitLab, writes nothing there
portfolio sync plan --remote gitlab-main --offline   # compares with the last baseline only
portfolio sync apply --remote gitlab-main
portfolio sync apply --remote gitlab-main --id iss_01ABC   # repeatable
```

Epics and milestones go to the remote's `group_path`, issues to the
`gitlab.path` of their project. Milestones are written first, then epics and
issues.

Baselines are stored in `.portfolio/sync/<remote>.json`. A linked item without
a baseline is adopted when both sides are identical, and is a conflict
otherwise. `portfolio sync snapshot` records the current state of all linked
items as the baseline; imports do it on their own.

## Conflicts

By default (`--conflict=fail`) a conflicting item is reported and left
untouched, and the other items still synchronize. Choose a side with:

```bash
portfolio sync apply --id iss_01ABC --conflict=local    # the local file wins
portfolio sync apply --id iss_01ABC --conflict=remote   # GitLab wins
```

`--conflict` only settles conflicts. `--source` forces the direction even
without one:

```bash
portfolio sync apply --id iss_01ABC --source=local
portfolio sync apply --id iss_01ABC --source=gitlab   # imports missing parents and milestones
```

Without `--id`, these options apply to the whole plan. `--force` is a
deprecated alias for `--source=local`.

## When an item cannot be synchronized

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

### Broken parents and milestones

Take the GitLab version with `--source=gitlab`, or fix the local reference:

```bash
portfolio sync apply --id iss_01ABC --detach-parent iss_01ABC
portfolio sync apply --id iss_01ABC --detach-milestone iss_01ABC
portfolio sync apply --id iss_01ABC --replace-parent iss_01ABC=epc_01XYZ
portfolio sync apply --id iss_01ABC --replace-milestone iss_01ABC=mil_01QAP4
```

A milestone deleted in GitLab but still present locally is recreated by a full
`sync apply`. To accept the deletion, delete it locally. A sync limited with
`--id` reports the item as blocked instead of recreating the milestone.

### Items missing from GitLab

An item that GitLab no longer returns was deleted, moved, or is no longer
visible to the token. Delete it locally or unlink it
([CLI](cli.md#delete-and-unlink), or `X` in the TUI Sync view).

## How GitLab is read

A plan first reads a light summary, then the details of the items that changed
on either side. With more than 50 linked items it uses GitLab's feed of
recently updated items instead of summarizing all of them, until the next full
verification.

## Full verification interval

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

## Dormant items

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
