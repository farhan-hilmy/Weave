# App API reference

These routes power the Weave web app. They are listed for contributors and for scripting a local instance. They are **not authenticated** — see [Security](../security.md). AI clients should use the [REST API](rest.md) or [MCP](mcp.md) instead.

All bodies are JSON. Errors return `{ "error": "message" }` with status 400 (invalid input), 404 (not found) or 500. Unknown `/api` paths return 404.

## Workspace

| Method | Path | Description |
|---|---|---|
| `GET` | `/api/state?workspaceId=` | Everything the app shows for one workspace: workspaces, projects, sources, knowledge, proposals, versions, integrations, activity. Defaults to the first workspace. **Includes integration tokens.** |
| `POST` | `/api/workspaces` | Create a workspace. Body: `name`. |
| `PATCH` | `/api/workspaces/{id}` | Rename. Body: `name`. |
| `POST` | `/api/demo/reset` | Replace all data with fresh demo data. Returns `{ ok, workspaceId }`. |

## Projects

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/projects` | Create. Body: `workspaceId`, `name`, optional `description`, `summary`, `icon`, `tags`. |
| `PATCH` | `/api/projects/{id}` | Update any of `name`, `description`, `summary`, `icon`, `tags`, `status` (`active` / `archived`). |
| `DELETE` | `/api/projects/{id}` | Delete the project with its sources, knowledge, proposals and versions. |

## Knowledge

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/projects/{projectId}/knowledge` | Create an item. Body: `title`, `content`, optional `knowledgeType` (default `fact`), `verificationStatus` (default `confirmed`), `tags`, `sourceId`, `excerpt`. |
| `PATCH` | `/api/knowledge/{id}` | Update any of `title`, `content`, `knowledgeType`, `verificationStatus`, `status`, `tags`, plus `changeDescription`. A change to title, content or verification creates a new version. |
| `DELETE` | `/api/knowledge/{id}` | Delete the item and its version history. |

## Sources and extraction

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/projects/{projectId}/sources` | Import. Body: `title`, `originalContent`, optional `sourceType` (default `text`), `originalContentRef`, `autoExtract`. Returns `201` with `{ source, proposals }`. If extraction fails, still `201`, with `extractionError` and the source marked `failed`. |
| `POST` | `/api/sources/{id}/extract` | Run extraction again. Returns `{ source, proposals }`, or `502` with the error. |
| `DELETE` | `/api/sources/{id}` | Delete the source. Knowledge created from it is kept. |

## Review queue

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/proposals/{id}/approve` | Approve into a knowledge item. Optional body overrides `title`, `content`, `knowledgeType`, `tags`, `verificationStatus` (default `confirmed`). Returns `{ proposal, knowledgeItem }`. |
| `POST` | `/api/proposals/{id}/reject` | Reject. |

Both return `400` if the proposal was already reviewed.

## Integrations

| Method | Path | Description |
|---|---|---|
| `POST` | `/api/integrations` | Create a credential. Body: `workspaceId`, `name`, optional `clientLabel`, `integrationType`, `projectPermissions` (`[{ projectId, access }]`), `permissions`. |
| `PATCH` | `/api/integrations/{id}` | Replace `projectPermissions` and/or `permissions`. |
| `POST` | `/api/integrations/{id}/rotate` | Issue a new token. |
| `POST` | `/api/integrations/{id}/revoke` | Revoke the credential. |
