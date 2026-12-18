# MCP reference

Weave exposes its knowledge to AI clients through the [Model Context Protocol](https://modelcontextprotocol.io) over HTTP.

| | |
|---|---|
| Endpoint | `POST /api/mcp` |
| Transport | [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports#streamable-http): one JSON-RPC 2.0 message per POST, answered with a single JSON response |
| Protocol versions | `2025-06-18` (preferred), `2025-03-26`, `2024-11-05` |
| Auth | `Authorization: Bearer <integration token>` |

Tested with the official MCP TypeScript SDK client and with `mcp-remote` (the bridge used by Claude Desktop).

## Transport details

- **Version negotiation.** `initialize` returns the version the client asked for if it is supported, otherwise `2025-06-18`. After that, clients send an `MCP-Protocol-Version` header; an unsupported value gets HTTP 400.
- **Notifications** such as `notifications/initialized`, and responses sent by the client, get HTTP **202** with an empty body.
- **No event stream and no sessions.** `GET` and `DELETE` on `/api/mcp` return HTTP **405** with `Allow: POST`. The server never sends requests or notifications to the client.
- **Batches** (JSON arrays of messages) are not supported.

## Errors

Authentication failures return an HTTP error status with a JSON-RPC error:

| HTTP | Meaning |
|---|---|
| 401 | Missing header or unknown token |
| 403 | Token has been revoked |

```json
{ "jsonrpc": "2.0", "id": 1, "error": { "code": -32001, "message": "Invalid integration token" } }
```

All other errors return HTTP 200 with a JSON-RPC error:

| Code | Meaning |
|---|---|
| `-32601` | Unknown method or tool |
| `-32602` | Invalid arguments: missing title/content, or project not found |
| `-32003` | The credential lacks access to the project, or lacks propose permission |

A request without an `id` is answered with `"id": 1`.

## Methods

### `initialize`

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "initialize",
  "params": { "protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": { "name": "my-agent", "version": "1.0.0" } }
}
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "protocolVersion": "2025-06-18",
    "serverInfo": { "name": "weave-mcp-server", "version": "1.1.0" },
    "capabilities": { "tools": { "listChanged": false } }
  }
}
```

### `ping`

Returns an empty result, `{ "jsonrpc": "2.0", "id": 7, "result": {} }`. Clients use it to check that the connection is alive.

### `tools/list`

Returns the four tools below with their input schemas.

### `tools/call`

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/call",
  "params": { "name": "get_project_context", "arguments": { "projectId": "proj_atlas_auth" } }
}
```

Tool results come back as one text block holding JSON:

```json
{ "jsonrpc": "2.0", "id": 2, "result": { "content": [ { "type": "text", "text": "{ … }" } ] } }
```

## Tools

### `list_projects`

Lists active projects in the credential's workspace that it has access to.

Arguments: none.

```json
{ "projects": [ { "id": "proj_atlas_auth", "name": "Atlas Auth Migration", "description": "…", "tags": ["security"], "updatedAt": "2026-12-18T10:10:03.724Z" } ] }
```

### `get_project_context`

Returns active knowledge for a project.

| Argument | Type | Required | |
|---|---|---|---|
| `projectId` | string | yes | |
| `includeUnconfirmed` | boolean | no | Also return `extracted`, `inferred` and `proposed` items. Default: confirmed only. |

```json
{
  "project": { "id": "proj_atlas_auth", "name": "Atlas Auth Migration", "summary": "…", "tags": ["security"] },
  "knowledgeCount": 1,
  "knowledge": [
    {
      "id": "kn_atlas_1",
      "type": "decision",
      "verification": "confirmed",
      "title": "Access tokens use RS256 with 15-minute TTL",
      "content": "All Atlas access tokens are stateless JWTs …",
      "tags": ["jwt", "rs256", "tokens"],
      "version": 2,
      "sources": ["Claude Thread: Refresh Token Reuse & Cookie Strategy"]
    }
  ]
}
```

### `search_project_knowledge`

Case-insensitive search over the titles, content and tags of active knowledge items.

| Argument | Type | Required | |
|---|---|---|---|
| `projectId` | string | yes | |
| `query` | string | yes | An empty query matches everything. |
| `knowledgeType` | string | no | Filter by type, e.g. `decision`. |

Returns `{ "matches": [ … ] }` with full knowledge items.

### `propose_knowledge`

Adds a proposal to the project's review queue. It never changes confirmed knowledge; a person must approve it.

Requires the `propose_knowledge` permission and *read & propose* access to the project.

| Argument | Type | Required | |
|---|---|---|---|
| `projectId` | string | yes | |
| `title` | string | yes | |
| `content` | string | yes | |
| `knowledgeType` | string | yes | One of the [knowledge types](rest.md#knowledge-types). |
| `tags` | string[] | no | Default: `["mcp-proposed"]` |
| `excerpt` | string | no | Supporting quote, max 240 characters. Default: the content. |

```json
{
  "status": "queued_for_review",
  "proposalId": "prop_1a2b3c4d",
  "message": "Proposal added to the project Knowledge Review Queue. A human must approve it before it becomes confirmed project knowledge."
}
```

Existing items with a similar title are attached to the proposal as potential duplicates, so the reviewer sees them.
