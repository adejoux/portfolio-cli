# Milestone release notes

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

## Publishing the customer notes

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
