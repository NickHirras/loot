# Ask Loot

The business brief, comparisons and alerts run in Go. They work with AI off,
which is the default. **Ask Loot** lets you inspect a question alongside the
evidence behind it, then choose where to send it. Demo mode always disables
outbound model calls.

## Try it without a model

1. Select an app or keep **All apps**. Open **Ask Loot** and pick a question.
2. Choose what to include with the aggregate brief. Leave private notes and
   reviews unchecked unless the question needs them.
3. Select **Preview prompt**. Check the dates, evidence and any sensitive text.
4. Choose **Copy for my agent** and paste the prompt into a trusted client.
   On a browser that blocks clipboard access, select the text and copy it
   manually.

For ongoing access, connect a client using [Loot’s read-only MCP server](api.md#3-ai-agents-via-mcp-loot-mcp).
Start with `loot_brief` for the summary. Ask for `loot_plan` to factor in goals
and product usage, `loot_radar` for market observations or `loot_social` for
audience detail. These tools return full reports and can expose private notes,
links and written reviews. The in-app excerpt limits apply only to Ask Loot.
Use a read token and give access only to clients you trust. Keep credentials
in client secret settings, outside version control.

## Get answers in Loot

Run an existing local model server, configure the Loot process and restart
it. The model name must match an installed model. Loot never installs weights
or starts a model server. The following are alternative `loot.yaml` examples.

### Ollama

```yaml
ai:
  provider: ollama
  model: your-installed-model
  base_url: http://127.0.0.1:11434
```

Loot posts to `/api/chat` at that base. Use a local model if the data must
stay on the machine. A loopback connection alone cannot prevent the model
server from forwarding requests elsewhere.

### OpenAI-compatible chat completions

```yaml
ai:
  provider: openai-compatible
  model: your-served-model
  base_url: http://127.0.0.1:8081/v1
```

This works with a compatible server such as llama.cpp configured to listen
on that address. The endpoint must accept `POST /chat/completions` relative
to the base URL with system and user messages, `stream: false` and
`max_tokens`. The example resolves to `/v1/chat/completions`.
For endpoints requiring bearer authentication, specify `ai.api_key_path` as
a protected file readable by Loot. Its contents take precedence over the
inline key.

### Network and privacy controls

- The example addresses are the defaults for the two providers. Loopback
  refers to the Loot server's network namespace, including inside a container.
- Loot rewrites `localhost` to `127.0.0.1`. For any other host outside numeric loopback, configure an HTTPS URL and explicitly
  enable `ai.allow_remote: true`. Check the operator’s retention policy before
  sending any business data. Loot rejects redirects.
- Restrict access to Loot before enabling a provider. Anyone with write access
  can request inference and incur costs. With no authentication or private
  network, anyone who can reach the server may have this access.
- The environment overrides YAML via `LOOT_AI_PROVIDER`, `LOOT_AI_MODEL`,
  `LOOT_AI_BASE_URL`, `LOOT_AI_API_KEY`, `LOOT_AI_API_KEY_PATH` and
  `LOOT_AI_ALLOW_REMOTE`. Set the provider to `disabled` to turn inference off.
- Only **Send** contacts a model. Answers are displayed as plain text. Loot
  stores no chat history, grants the model no tools and never executes its
  suggestions. A model can still misunderstand the evidence or follow a
  malicious review. Verify its claims before acting.

## Evidence and limits

Every prompt includes the selected [brief](brief.md) and its warnings. Text
and data from other reports are optional.

| Selection | What is included |
| --- | --- |
| Plan | Up to 3 business context entries first, then recent entries up to 10 total. Global context is available within app scopes. |
| Radar | Public metric changes and freshness for up to 12 targets, excluding saved URLs and notes |
| Reviews | Up to 12 recent review excerpts from the last 90 days across stores in the selected scope |
| Competitor reviews | Up to 12 lines explicitly tagged `Review:` on competitor targets in [Radar](radar.md) |

To compare feedback, add an anonymized observation such as
`Review: The timer is easy to start but hard to pause.` to a competitor.
Use one tagged line per excerpt. Open **Compare reviews** and select both
review sources. Saved competitor excerpts are a hand-picked sample. Their
observation dates can differ from publication dates.

Review excerpts are limited to 360 characters each. The review author, device,
reply, link and internal review ID fields are excluded. Loot masks common
contact details in excerpts, but free text can still identify someone. Omit
the source if the preview shows sensitive data. Planning notes and outcomes are clipped after 500
characters. They and the typed question are shared without redaction.

## HTTP workflow

Both POST requests require `Content-Type: application/json`, the same app
scope and normal write access. View `GET /api/ai/status` for availability.
The first request never contacts a provider.

```http
POST /api/ai/prepare?app=Example
Content-Type: application/json

{"question":"Which change deserves attention?","plan":false,"reviews":false,"radar":false,"peer_reviews":false}
```

Inspect `prompt` and repeat the same JSON at `POST /api/ai/ask?app=Example`
with the returned `digest` field added. A successful response contains
`answer`. If any evidence or provider setting covered by the digest changes,
Loot returns 409 and requires a fresh preview.

Questions are limited to 1,500 characters. If the evidence is too large (413),
narrow the app scope or deselect sources. There is one inference slot per
server and a two-minute timeout. A 429 means another request is running.
For a 502 check the model name, server address, available model context and
credentials. Provider errors are withheld because they can contain private data.
