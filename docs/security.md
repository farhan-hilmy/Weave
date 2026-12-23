# Security

!!! danger "Weave has no user login"
    The web app and its `/api` routes are open to anyone who can reach the server. `GET /api/state` returns every integration token in the workspace. Run Weave on your own machine or a trusted private network. Do not expose it to the internet as-is.

## What is protected

| Surface | Protection |
|---|---|
| Web app and app API (`/api/*`) | None |
| REST API (`/api/v1/*`) | Integration bearer token, scoped per project |
| MCP (`/api/mcp`) | Integration bearer token, scoped per project |
| OAuth metadata, registration and token (`/.well-known/*`, `/oauth/register`, `/oauth/token`) | Public by design. A token is only issued for a code approved on the approval page, with a matching PKCE verifier. |
| OAuth approval page (`/oauth/authorize`) | None, or `WEAVE_OAUTH_PASSWORD` if set |

Integration tokens limit what an **AI client** can do: which projects it reads, and whether it may propose. They do not protect the app itself.

## Exposing only the AI endpoints

AI clients that connect from the cloud, such as claude.ai and ChatGPT, need Weave on a public HTTPS address. You can make that safe without a login in Weave itself by putting a login (for example [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/policies/access/)) in front of everything **except** the paths AI clients call:

| Leave open to AI clients | Keep behind your login |
|---|---|
| `/api/mcp`, `/api/v1/*` (token protected) | The web app and the other `/api/*` routes |
| `/.well-known/oauth-*`, `/oauth/register`, `/oauth/token` | `/oauth/authorize` (the approval page) |

The approval page then shows your login first, so only you can approve a client. Also set `WEAVE_PUBLIC_URL` to the public address.

### Without a login service: publish only the AI paths

A simpler option is to publish only the AI paths and keep the web app off the internet entirely. With [Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/), an ingress rule can forward just those paths and answer everything else with 404:

```yaml
ingress:
  - hostname: weave.example.com
    path: ^/(api/mcp|api/v1/projects/[^/]+/(context|proposals)|\.well-known/oauth-(protected-resource|authorization-server)(/.*)?|oauth/(register|token|authorize))$
    service: http://localhost:3000
  - service: http_status:404
```

The approval page is then public, so set a long random `WEAVE_OAUTH_PASSWORD`. You keep using the web app at `http://localhost:3000` on your own machine.

## Recommendations

- **Bind to a private network.** The server listens on all interfaces. Use a firewall, or put it behind a reverse proxy that adds authentication (for example an SSO proxy, or HTTP basic auth over HTTPS) if others need access.
- **Use HTTPS** for any connection that leaves your machine; tokens travel in headers.
- **Give clients the least access they need.** Leave *Allow submitting proposals* unchecked unless the client must propose, and create credentials from inside a project to limit them to that project.
- **Rotate tokens** when someone leaves or a token may have leaked. **Revoke** clients you no longer use.
- **Keep secrets out of git.** `GEMINI_API_KEY` belongs in `.env` (git-ignored), never in `.env.example`. `db.json` contains tokens; don't share copies.

## Human review

AI-extracted and client-submitted knowledge never becomes confirmed on its own. Every proposal waits for a person to approve it, and AI clients receive only confirmed knowledge by default.
