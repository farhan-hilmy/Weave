# Connecting AI clients

AI clients connect with an **integration credential**: a bearer token tied to one workspace, with access set per project.

## 1. Create a credential

In the app, open **Integrations → New Integration Client** and fill in:

- **Client Name** and **Integration Category** (MCP, REST API, Claude, Cursor, other). These are labels; they don't change what the credential can do.
- **Allow submitting proposals to the Review Queue.** Checked: the client can read and propose. Unchecked: read only.

Which projects the credential can reach depends on where you create it:

- From the workspace **Integrations** page: every active project in the workspace.
- From a project's **Integrations** tab: only that project.

To give a credential a different mix — for example read on one project and propose on another — use the app API: [`PATCH /api/integrations/{id}`](api/app.md#integrations) with `projectPermissions` set to `[{ "projectId": "…", "access": "read" | "read_propose" }]`.

The token looks like `wv_live_…`. Copy it from the integration card. A credential shows *disconnected* until its first successful request.

- **Rotate** issues a new token; the old one stops working at once.
- **Revoke** blocks the credential permanently. Requests with it get HTTP 403.

!!! warning "Treat tokens like passwords"
    Anyone with a token can read the projects it has access to. Don't commit tokens or paste them into shared documents.

## 2. Configure the client

Replace `https://weave.example.com` with your server's address (`http://localhost:3000` locally) and `wv_live_…` with your token. The **MCP & REST Client Setup** panel in the app shows these snippets with your own values filled in.

### Claude Desktop

Claude Desktop connects to remote MCP servers through [`mcp-remote`](https://www.npmjs.com/package/mcp-remote) (needs Node.js). Add to `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "weave": {
      "command": "npx",
      "args": [
        "-y",
        "mcp-remote",
        "https://weave.example.com/api/mcp",
        "--header",
        "Authorization: Bearer wv_live_…"
      ]
    }
  }
}
```

### Cursor

Add to `.cursor/mcp.json` (project) or `~/.cursor/mcp.json` (global):

```json
{
  "mcpServers": {
    "weave": {
      "url": "https://weave.example.com/api/mcp",
      "headers": {
        "Authorization": "Bearer wv_live_…"
      }
    }
  }
}
```

### claude.ai (web and mobile)

claude.ai connects from Anthropic's servers, so Weave must be on a public HTTPS address (see [Security](security.md#exposing-only-the-ai-endpoints)).

Add a custom connector with the URL `https://weave.example.com/api/mcp`, and add a request header with the value `Bearer wv_live_…`. claude.ai sends the header exactly as typed, so include the word `Bearer` and the space.

### ChatGPT

ChatGPT also connects from its own servers and needs a public HTTPS address. It cannot send a fixed token, so it uses Weave's [OAuth sign-in](api/mcp.md#oauth-sign-in) instead, and you don't create a credential first.

1. In ChatGPT's settings for custom MCP connectors, add the URL `https://weave.example.com/api/mcp` and choose **OAuth** authentication.
2. ChatGPT opens Weave's approval page. Choose the workspace, decide whether ChatGPT may submit proposals, and click **Allow access**.
3. A credential named after the client appears on the **Integrations** page. Revoke it there to disconnect ChatGPT.

### Any HTTP client

```bash
# Fetch confirmed project context
curl -H "Authorization: Bearer wv_live_…" \
  "https://weave.example.com/api/v1/projects/proj_atlas_auth/context"

# Propose new knowledge for human review
curl -X POST -H "Authorization: Bearer wv_live_…" \
  -H "Content-Type: application/json" \
  -d '{"title":"API Rate Limit","content":"120 req/min per token","knowledgeType":"constraint"}' \
  "https://weave.example.com/api/v1/projects/proj_atlas_auth/proposals"
```

## 3. Verify the connection

In **Integrations → Verify Live MCP / REST Connection**, pick the credential, a project and an action, then **Send Live Request**. The raw response is shown and the credential switches to *connected*. Each request is logged in the workspace activity feed.

See the [MCP reference](api/mcp.md) and [REST reference](api/rest.md) for every tool and endpoint.
