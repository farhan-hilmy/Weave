# MCP reference

Weave exposes its knowledge to AI clients through the [Model Context Protocol](https://modelcontextprotocol.io) over HTTP.

| | |
|---|---|
| Endpoint | `POST /api/mcp` |
| Transport | [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports#streamable-http): one JSON-RPC 2.0 message per POST, answered with a single JSON response |
| Protocol versions | `2025-06-18` (preferred), `2025-03-26`, `2024-11-05` |
| Auth | `Authorization: Bearer <integration token>`, either created on the Integrations page or obtained through [OAuth sign-in](#oauth-sign-in) |

Tested with the official MCP TypeScript SDK client (fixed token and OAuth sign-in) and with `mcp-remote` (the bridge used by Claude Desktop).

## OAuth sign-in

Some clients, such as ChatGPT, cannot be given a fixed token. They sign in with OAuth instead, following the [MCP authorization spec](https://modelcontextprotocol.io/specification/2025-06-18/basic/authorization):

1. A request without a token gets HTTP **401** with `WWW-Authenticate: Bearer resource_metadata="<base>/.well-known/oauth-protected-resource"`.
2. The client reads the metadata and registers itself at `/oauth/register`.
3. Your browser opens Weave's approval page. You choose the workspace, choose whether the client may submit proposals, and click **Allow access**.
4. The client receives a token. It is an ordinary integration credential: it appears on the **Integrations** page and can be revoked there.

The approval covers all *active* projects in the workspace at that moment, like a credential created on the workspace Integrations page.

| Endpoint | Purpose |
|---|---|
| `GET /.well-known/oauth-protected-resource` | Protected resource metadata ([RFC 9728](https://www.rfc-editor.org/rfc/rfc9728)) |
| `GET /.well-known/oauth-authorization-server` | Authorization server metadata ([RFC 8414](https://www.rfc-editor.org/rfc/rfc8414)) |
| `POST /oauth/register` | Dynamic client registration ([RFC 7591](https://www.rfc-editor.org/rfc/rfc7591)). Public clients only (`token_endpoint_auth_method: none`). Redirect URIs must use `https`, or `http` on localhost. |
| `GET /oauth/authorize` | The approval page. Requires PKCE with `S256`. |
| `POST /oauth/token` | Exchanges the code for a token (`grant_type=authorization_code` with `code_verifier`). Codes are single use and expire after 5 minutes. |

Tokens do not expire, so no refresh tokens are issued.

!!! warning "Protect the approval page"
    Anyone who can open `/oauth/authorize` can grant themselves access. When Weave is reachable from the internet, put the approval page behind a login (for example Cloudflare Access) or set `WEAVE_OAUTH_PASSWORD`. See [Security](../security.md).

## Transport details

- **Version negotiation.** `initialize` returns the version the client asked for if it is supported, otherwise `2025-06-18`. After that, clients send an `MCP-Protocol-Version` header; an unsupported value gets HTTP 400.
- **Notifications** such as `notifications/initialized`, and responses sent by the client, get HTTP **202** with an empty body.
- **No event stream and no sessions.** `GET` and `DELETE` on `/api/mcp` return HTTP **405** with `Allow: POST`. The server never sends requests or notifications to the client.
- **Batches** (JSON arrays of messages) are not supported.

## Errors

Authentication failures return an HTTP error status with a JSON-RPC error:

| HTTP | Meaning |
|---|---|
| 401 | Missing header or unknown token. The `WWW-Authenticate` header points OAuth clients at the sign-in. |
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
