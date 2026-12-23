# Configuration

The server reads environment variables. It also loads a `.env` file from the directory it runs in; variables already set in the environment take precedence over the file.

| Variable | Default | Purpose |
|---|---|---|
| `GEMINI_API_KEY` | *(none)* | Gemini API key for AI extraction. Without it, imports still work but extraction fails with a clear message. |
| `GEMINI_MODEL` | `gemini-4-hydrogen` | Gemini model used for extraction. Any model your key can use for `generateContent` works. |
| `PORT` | `3000` | Port the server listens on (all interfaces). |
| `WEAVE_DATA_DIR` | `.weave-data` | Directory holding `db.json`. |
| `WEAVE_DIST_DIR` | `dist` | Directory of the built frontend that the server serves. |
| `WEAVE_PUBLIC_URL` | *(from each request)* | Public address of Weave, such as `https://weave.example.com`, used in the [OAuth](api/mcp.md#oauth-sign-in) metadata. Without it, the address comes from the request's `Host` and `X-Forwarded-Proto` headers. Set it when Weave runs behind a proxy or tunnel. |
| `WEAVE_APP_PASSWORD` | *(none)* | Turns on the [password login](security.md#the-password-login) for the web app and its `/api` routes. AI client endpoints keep using their tokens. Without it, the app is open to anyone who can reach it. |
| `WEAVE_OAUTH_PASSWORD` | *(none)* | Password for the OAuth approval page. With `WEAVE_APP_PASSWORD` set, being signed in is enough and this is optional. Needed when only the AI paths are public. |

Frontend dev server only:

| Variable | Default | Purpose |
|---|---|---|
| `WEAVE_API_URL` | `http://localhost:3000` | Where Vite forwards `/api` requests during `bun run dev`. |

## Gemini behaviour

- One extraction may take up to **3 minutes**; after that it fails.
- When Gemini is temporarily unavailable (HTTP 429, 500, 502, 503 or 504), the server retries up to 3 attempts in total, waiting 2 s and then 5 s, or longer if Gemini sends a `Retry-After` header (at most 10 s).
- Invalid keys and bad requests are not retried. The error is shown on the source, which is marked *failed*; use **Reprocess** to try again.

## Data storage

All data lives in a single JSON file, `$WEAVE_DATA_DIR/db.json`. The server re-reads it on every request, so a manual edit takes effect immediately, and writes it atomically (temporary file, then rename).

Back it up by copying the file. It contains integration tokens, so treat copies as secrets.
