# Troubleshooting

## Check the setup

```bash
portfolio validate                             # local files
portfolio doctor --remote gitlab-main          # configuration, GitLab schema
portfolio doctor --remote gitlab-main --full   # adds read-only queries
portfolio doctor --remote gitlab-main --json   # for CI
```

`doctor` never writes to GitLab. It checks that the GitLab instance supports
every GraphQL operation Portfolio uses, and exits with an error only on a
blocking problem.

## Trace GitLab requests

| Command | Option | Output |
|---|---|---|
| `sync`, `import`, `refresh` | `--debug-graphql` | terminal |
| `doctor` | `--debug` | stderr |
| `tui` | `--debug` | `.portfolio/tui.log` |

```bash
portfolio sync apply --remote gitlab-main --debug-graphql 2> graphql-debug.log
```

Requests and responses share a `request_id`. Tokens and authentication headers
are never logged, but descriptions and other portfolio data are: treat traces
as sensitive.

The TUI always logs its operations to `.portfolio/tui.log` (`--log-file` to
change it), rotated at about 5 MiB.

## Common problems

**`read template …: no such file or directory`**: the configured default
template does not exist. See [Templates](cli.md#templates).

**An item stays blocked**: its label, user, status, parent or milestone does
not exist in GitLab. See
[When an item cannot be synchronized](sync.md#when-an-item-cannot-be-synchronized).

**An item deleted in GitLab is not reported**: run `portfolio sync plan --full`.
See [Full verification interval](sync.md#full-verification-interval).

**Search results look wrong**: rebuild the index with `portfolio search index`.
