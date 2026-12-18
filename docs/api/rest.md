# REST API reference

The external REST API gives AI clients and scripts the same access as [MCP](mcp.md), over plain HTTP.

| | |
|---|---|
| Base path | `/api/v1` |
| Auth | `Authorization: Bearer <integration token>` |
| Format | JSON request and response bodies |

## Errors

Errors return a JSON body `{ "error": "message" }`.

| Status | Meaning |
|---|---|
| 400 | Missing or invalid fields, or malformed JSON |
| 401 | Missing `Authorization` header, or unknown token |
| 403 | Token revoked, no access to the project, or no propose permission |
| 404 | Project not found in the credential's workspace |

## Get project context

```
GET /api/v1/projects/{projectId}/context
```

Returns the project and its **confirmed, active** knowledge items. Requires read access to the project.

```bash
curl -H "Authorization: Bearer wv_live_…" \
  "http://localhost:3000/api/v1/projects/proj_atlas_auth/context"
```

```json
{
  "project": {
    "id": "proj_atlas_auth",
    "name": "Atlas Auth Migration",
    "description": "…",
    "summary": "…",
    "tags": ["security", "identity"],
    "updatedAt": "2026-12-18T10:10:03.724Z"
  },
  "knowledgeCount": 1,
  "knowledge": [
    {
      "id": "kn_atlas_1",
      "type": "decision",
      "verification": "confirmed",
      "title": "Access tokens use RS256 with 15-minute TTL",
      "content": "…",
      "tags": ["jwt"],
      "version": 2,
      "sources": [
        {
          "sourceId": "src_atlas_claude_1",
          "sourceTitle": "Claude Thread: Refresh Token Reuse & Cookie Strategy",
          "sourceType": "claude",
          "excerpt": "Keep access tokens short-lived (15 minutes) …",
          "timestamp": "2026-12-13T07:48:01.473Z"
        }
      ]
    }
  ]
}
```

Unlike MCP's `get_project_context`, `sources` here holds full source references, not only titles.

## Propose knowledge

```
POST /api/v1/projects/{projectId}/proposals
```

Adds a proposal to the project's review queue. Requires *read & propose* access to the project.

| Field | Type | Required | |
|---|---|---|---|
| `title` | string | yes | |
| `content` | string | yes | |
| `knowledgeType` | string | no | Default: `fact` |
| `tags` | string[] | no | Default: `["api-proposed"]` |
| `excerpt` | string | no | Supporting quote, max 220 characters. Default: the content. |

```bash
curl -X POST -H "Authorization: Bearer wv_live_…" \
  -H "Content-Type: application/json" \
  -d '{"title":"API Rate Limit","content":"120 req/min per token","knowledgeType":"constraint"}' \
  "http://localhost:3000/api/v1/projects/proj_atlas_auth/proposals"
```

Response `201 Created`:

```json
{
  "status": "queued_for_review",
  "proposal": {
    "id": "prop_1a2b3c4d",
    "projectId": "proj_atlas_auth",
    "proposedTitle": "API Rate Limit",
    "proposedContent": "120 req/min per token",
    "knowledgeType": "constraint",
    "reviewStatus": "pending",
    "…": "…"
  }
}
```

## Reference values

### Knowledge types

`fact`, `decision`, `requirement`, `assumption`, `constraint`, `idea`, `question`

### Verification levels

| Level | Meaning |
|---|---|
| `confirmed` | Verified by a person |
| `extracted` | Taken directly from a source, not yet verified |
| `inferred` | Derived or assumed, not stated outright |
| `proposed` | Suggested, awaiting a decision |

### Source types

`chatgpt`, `claude`, `gemini`, `markdown`, `pdf`, `text`, `other`
