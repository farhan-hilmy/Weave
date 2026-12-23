# Security

!!! danger "Set a password before Weave is reachable by others"
    Without `WEAVE_APP_PASSWORD`, the web app and its `/api` routes are open to anyone who can reach the server, and `GET /api/state` returns every integration token in the workspace. Without a password, run Weave only on your own machine or a trusted private network.

## What is protected

| Surface | Protection |
|---|---|
| Web app and app API (`/api/*`) | Password login when `WEAVE_APP_PASSWORD` is set; otherwise none |
| REST API (`/api/v1/*`) | Integration bearer token, scoped per project |
| MCP (`/api/mcp`) | Integration bearer token, scoped per project |
| OAuth metadata, registration and token (`/.well-known/*`, `/oauth/register`, `/oauth/token`) | Public by design. A token is only issued for a code approved on the approval page, with a matching PKCE verifier. |
| OAuth approval page (`/oauth/authorize`) | The app login when `WEAVE_APP_PASSWORD` is set, or `WEAVE_OAUTH_PASSWORD`; otherwise none |

Integration tokens limit what an **AI client** can do: which projects it reads, and whether it may propose. The password login protects the app itself.

## The password login

Set `WEAVE_APP_PASSWORD` to turn it on. There is one password, for the owner; there are no separate user accounts.

- Signing in sets a session cookie that lasts **30 days**. It is `HttpOnly`, `SameSite=Lax`, and HTTPS-only when Weave is reached over HTTPS.
- **Changing the password signs out every session.**
- After **5 wrong passwords** from one address, that address must wait **5 minutes**. Behind Cloudflare, the visitor's address comes from the `CF-Connecting-IP` header.
- **Settings → Log Out** ends the session in that browser.
- When the login is on, approving an AI client on the OAuth approval page only requires being signed in. If `WEAVE_OAUTH_PASSWORD` is also set, a visitor who is not signed in can approve with that password instead.

Use a long random password: the login page is on the internet.

## Putting Weave online

AI clients that connect from the cloud, such as claude.ai and ChatGPT, need Weave on a public HTTPS address. Two safe setups:

### Whole app, behind the password login

Set `WEAVE_APP_PASSWORD` and `WEAVE_PUBLIC_URL`, then publish Weave over HTTPS, for example with [Cloudflare Tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/):

```yaml
ingress:
  - hostname: weave.example.com
    service: http://localhost:3000
  - service: http_status:404
```

You open the app from anywhere and sign in; AI clients keep using their tokens or the OAuth sign-in.

### Only the AI paths

To keep the web app off the internet entirely, forward just the paths AI clients call and answer everything else with 404:

```yaml
ingress:
  - hostname: weave.example.com
    path: ^/(api/mcp|api/v1/projects/[^/]+/(context|proposals)|\.well-known/oauth-(protected-resource|authorization-server)(/.*)?|oauth/(register|token|authorize))$
    service: http://localhost:3000
  - service: http_status:404
```

The approval page is then public without the app login, so set a long random `WEAVE_OAUTH_PASSWORD`. You keep using the web app at `http://localhost:3000` on your own machine.

A login service in front of Weave, such as [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/policies/access/), also works. Leave `/api/mcp`, `/api/v1/*`, `/.well-known/oauth-*`, `/oauth/register` and `/oauth/token` open to AI clients; put everything else, including `/oauth/authorize`, behind it.

## Recommendations

- **Use HTTPS** for any connection that leaves your machine; passwords and tokens travel in requests.
- **Without a password, bind to a private network.** The server listens on all interfaces. Use a firewall if others share the network.
- **Give clients the least access they need.** Leave *Allow submitting proposals* unchecked unless the client must propose, and create credentials from inside a project to limit them to that project.
- **Rotate tokens** when someone leaves or a token may have leaked. **Revoke** clients you no longer use.
- **Keep secrets out of git.** `GEMINI_API_KEY` and the passwords belong in `.env` (git-ignored), never in `.env.example`. `db.json` contains tokens; don't share copies.

## Human review

AI-extracted and client-submitted knowledge never becomes confirmed on its own. Every proposal waits for a person to approve it, and AI clients receive only confirmed knowledge by default.
