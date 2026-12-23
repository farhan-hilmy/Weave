# Weave

**One project. Every AI. One shared intelligence.**

Weave keeps a project's knowledge — decisions, requirements, constraints, open questions — in one place, and shares it with every AI tool your team uses. You import conversations and documents, AI extracts proposals, a person approves them, and Claude, Cursor or any other client reads the confirmed knowledge over MCP or a REST API.

📖 **Documentation:** https://farhan-hilmy.github.io/Weave/

## How it works

1. **Import a source** — a ChatGPT, Claude or Gemini conversation, a Markdown RFC, meeting notes.
2. **AI extracts proposals** — Gemini turns the source into candidate knowledge items, each quoting the line it came from, and flags duplicates and contradictions with existing knowledge.
3. **A person reviews them** — approve, edit or reject. Only approved items become confirmed knowledge.
4. **AI clients read it** — connected clients fetch confirmed knowledge and can propose new items, which go back into the review queue. Claude Desktop, Cursor and claude.ai connect with a token; ChatGPT signs in with OAuth.

## Quick start

Requirements: [Go](https://go.dev/dl/) 1.26+, [Bun](https://bun.sh) (or Node.js with npm), and a [Gemini API key](https://aistudio.google.com) for AI extraction.

```bash
bun install
cp .env.example .env          # then set GEMINI_API_KEY in .env

bun run dev:server            # Go API on http://localhost:3000
bun run dev                   # in a second terminal: frontend on http://localhost:5173
```

Open http://localhost:5173. The first start creates a demo workspace in `.weave-data/db.json`.

## Commands

| Command | What it does |
|---|---|
| `bun run dev:server` | Run the Go API server (port 3000) |
| `bun run dev` | Run the Vite frontend dev server; it forwards `/api` to the Go server |
| `bun run build` | Build the frontend into `dist/` |
| `bun run build:server` | Build the server binary into `bin/` |
| `bun run start` | Run the server, serving the API and the built frontend |
| `bun run test:server` | Run the Go tests |
| `bun run lint` | Type-check the frontend |

## Project layout

```
cmd/weave/         Go server entry point
internal/api/      HTTP routes, external REST API, MCP endpoint, OAuth, login
internal/store/    JSON-file database and demo data
internal/ai/       Gemini knowledge extraction
src/               React frontend
docs/              Documentation (published to GitHub Pages)
```

## Security

Set `WEAVE_APP_PASSWORD` in `.env` before anyone else can reach the server: it puts the app behind a password login. Without it, anyone who can reach the server can use the app and read its integration tokens. AI clients use their own tokens or OAuth sign-in either way. See [Security](https://farhan-hilmy.github.io/Weave/security/) for putting Weave online safely.
