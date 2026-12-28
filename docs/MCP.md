# Model Context Protocol (MCP) server

AnubisWatch has a built-in MCP server. An assistant such as Claude Code can use
it to read monitors, checks and incidents, to run a check, to add a monitor and
to acknowledge an incident.

## Connect

- **Address:** `<dashboard address>/api/v1/mcp`, for example
  `https://monitor.example.com/api/v1/mcp`
- **Transport:** HTTP. Each request is a JSON-RPC 2.0 `POST`; there is no event
  stream.
- **Protocol version:** `2024-11-05`
- **Sign-in:** `Authorization: Bearer <API key>`

Create the key in the dashboard under **Settings → Integrations → API Keys**. The assistant can
do what the key's role allows. Choose `viewer` if it should only read; running
checks, adding monitors and acknowledging incidents need `editor` or higher.

### Claude Code

```bash
claude mcp add --transport http anubis https://monitor.example.com/api/v1/mcp \
  --header "Authorization: Bearer $ANUBIS_API_KEY"
claude mcp list
```

Then ask, for example, "Which monitors are down?" or "Show the open incidents".

### Without an MCP client

```bash
curl -s https://monitor.example.com/api/v1/mcp \
  -H "Authorization: Bearer $ANUBIS_API_KEY" -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call",
       "params":{"name":"list_souls","arguments":{"status":"dead"}}}'
```

## Tools

A monitor is called a *soul* and a check result a *judgment*. Results are JSON
in the first text block. When a list was cut, a second text block says how many
there are.

| Tool | Arguments | What it does |
|------|-----------|--------------|
| `list_souls` | `status`, `limit` (at most 100), `offset` | Monitors with their current status |
| `get_soul` | `soul_id` | One monitor's settings and current status |
| `get_judgments` | `soul_id`, `limit` (default 10) | Its checks of the last 24 hours, newest first |
| `list_incidents` | `status` | The newest 100 incidents; without a status, those not resolved |
| `get_stats` | none | Monitors by status, checks and failures of the last 24 hours, alert counters |
| `force_check` | `soul_id` | Runs a check now (editor) |
| `create_soul` | `name`, `type`, `target`, `interval` | Adds a monitor (editor) |
| `acknowledge_incident` | `incident_id` | Acknowledges an incident (editor) |

Monitor status is `alive` (up), `dead` (down), `degraded`, `unknown` (not
checked yet) or `embalmed` (in maintenance). Incident status is `open`,
`acknowledged` or `resolved`; `active` means the first two and `all` every one.

`GET /api/v1/mcp/tools` returns the same list with each tool's input schema.

## Resources

| URI | Content |
|-----|---------|
| `anubis://status/current` | Overall status (`operational`, `degraded` or `outage`), monitors by status and open incidents |
| `anubis://docs/getting-started` | Short introduction |
| `anubis://docs/api-reference` | Main REST endpoints |

## Prompts

| Prompt | Argument |
|--------|----------|
| `analyze-soul` | `soul_id` |
| `incident-summary` | none |
| `create-monitor-guide` | `target_type`: `website`, `api` or `server` |

## Limits and errors

Answers cover the key's workspace only. Requests count towards the same rate
limits as the REST API. A missing or wrong key gets HTTP 401. Other errors are
JSON-RPC errors:

| Code | Meaning |
|------|---------|
| `-32700` | The request is not valid JSON |
| `-32601` | Unknown method or tool |
| `-32602` | Invalid parameters, unknown resource or prompt |
| `-32603` | The tool failed or the role may not use it; the message says why |
| `-32002` | A workspace quota refused the change |
