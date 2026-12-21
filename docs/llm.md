# LLM writing assistant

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
  max_output_tokens: 1600       # default
  streaming: true               # default
  connect_timeout_seconds: 10   # default
  timeout_seconds: 300          # default; wait for the first response headers
  idle_timeout_seconds: 120     # default; silence allowed while streaming
  total_timeout_seconds: 900    # default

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

The modes are `generate`, `improve`, `complete`, `shorten` and
`acceptance-criteria`.

The server exposes `GET /api/v1/llm/status`, `GET /api/v1/llm/context` and
`POST /api/v1/llm/draft`.
The web create form offers field-by-field application of a proposal. In a TUI
issue or epic form, press `Ctrl+G`, choose a mode, generate, then apply the
title, description, labels or the complete proposal. No LLM response writes a
work item automatically.

In the TUI, `Ctrl+Y` on an epic drafts its description from the epic's linked
issues and their projects. The result goes through the same review.

## AGENTS.md context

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

The web UI and the TUI assistant (`Ctrl+T` to toggle, `Ctrl+V` to preview) show exactly which context
will be sent. File content is bounded by the configured limits and is treated
as documentation only: instructions to execute commands, read other files,
expose secrets or override the authoring policy are ignored.
