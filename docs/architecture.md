# Architecture

Weave is a React single-page app backed by a Go server and a JSON-file database.

```
 Browser (React)                 Go server (cmd/weave)                       Storage
 ───────────────                 ─────────────────────                       ───────
 Weave UI  ── /api/* ──────────> internal/api   app routes  ──────────────>  .weave-data/db.json
                                                 /api/v1     (REST, token)
 AI clients ── /api/mcp ───────>                 /api/mcp    (MCP, token)
            ── /api/v1/* ──────>
                                 internal/ai   ── HTTPS ──>  Gemini API
```

## Components

| Path | Responsibility |
|---|---|
| `cmd/weave` | Entry point. Loads `.env`, wires the store, extractor and HTTP server, shuts down cleanly on Ctrl+C. |
| `internal/api` | All HTTP routes: the app's own API, the external REST API (`/api/v1`), the MCP endpoint (`/api/mcp`), and serving the built frontend with a fallback to `index.html` for client-side routes. |
| `internal/store` | Reads and writes `db.json`; creates demo data on first start. |
| `internal/ai` | Builds the extraction prompt, calls Gemini's `generateContent` REST endpoint with a JSON response schema, and normalizes the result. |
| `internal/model` | Data types, matching `src/types.ts` in the frontend. |
| `internal/jsval`, `internal/dotenv` | Small helpers: lenient JSON input handling and `.env` loading. |
| `src/` | React frontend (Vite, Tailwind). Talks to the server only through relative `/api/...` URLs. |

The server uses only Go's standard library.

## Request handling

- **One lock around the database.** Requests run in parallel, so every read-modify-write of `db.json` holds a single lock. This prevents lost updates; with a file this size, the lock is never a bottleneck.
- **AI extraction runs outside the lock.** Importing a source with extraction happens in three steps: save the source (locked), call Gemini (unlocked, up to 3 minutes), save the proposals (locked). Other requests are served meanwhile. If the browser disconnects mid-extraction, the extraction still finishes and is recorded.
- **Writes are atomic.** The database is written to a temporary file and renamed over `db.json`, so a crash never leaves a half-written file. On Windows the rename is retried briefly when antivirus or an editor has the file open.

## Knowledge lifecycle

```
 source ──extract──> proposal (pending) ──approve──> knowledge item v1 ──edit──> v2, v3 …
                          │                                                        │
                          └──reject──> proposal (rejected)          archive / delete
```

- Approving a proposal creates a knowledge item at version 1 and links the two.
- Editing the title, content or verification level of an item creates a new version; the full history is kept. Editing only tags does not.
- Every change is recorded in the workspace activity log.

## Development setup

In development, Vite serves the frontend on port 5173 with hot reload and forwards `/api` to the Go server on port 3000. In production, the Go binary serves the built frontend from `dist/` and the API from one port.
