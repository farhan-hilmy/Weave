# Security

!!! danger "Weave has no user login"
    The web app and its `/api` routes are open to anyone who can reach the server. `GET /api/state` returns every integration token in the workspace. Run Weave on your own machine or a trusted private network. Do not expose it to the internet as-is.

## What is protected

| Surface | Protection |
|---|---|
| Web app and app API (`/api/*`) | None |
| REST API (`/api/v1/*`) | Integration bearer token, scoped per project |
| MCP (`/api/mcp`) | Integration bearer token, scoped per project |

Integration tokens limit what an **AI client** can do: which projects it reads, and whether it may propose. They do not protect the app itself.

## Recommendations

- **Bind to a private network.** The server listens on all interfaces. Use a firewall, or put it behind a reverse proxy that adds authentication (for example an SSO proxy, or HTTP basic auth over HTTPS) if others need access.
- **Use HTTPS** for any connection that leaves your machine; tokens travel in headers.
- **Give clients the least access they need.** Leave *Allow submitting proposals* unchecked unless the client must propose, and create credentials from inside a project to limit them to that project.
- **Rotate tokens** when someone leaves or a token may have leaked. **Revoke** clients you no longer use.
- **Keep secrets out of git.** `GEMINI_API_KEY` belongs in `.env` (git-ignored), never in `.env.example`. `db.json` contains tokens; don't share copies.

## Human review

AI-extracted and client-submitted knowledge never becomes confirmed on its own. Every proposal waits for a person to approve it, and AI clients receive only confirmed knowledge by default.
