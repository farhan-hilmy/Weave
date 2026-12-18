# Getting started

## Requirements

- [Go](https://go.dev/dl/) 1.26 or later, for the server.
- [Bun](https://bun.sh), or Node.js with npm, for the frontend. The examples use `bun`; `npm run …` works the same.
- A Gemini API key, for AI extraction. Everything else works without one.

## 1. Install

```bash
git clone https://github.com/farhan-hilmy/Weave.git
cd Weave
bun install
```

## 2. Add your Gemini key

Create a key in [Google AI Studio](https://aistudio.google.com) (**Get API key → Create API key**). Then:

```bash
cp .env.example .env
```

and set it in `.env`:

```bash
GEMINI_API_KEY="your-key-here"
```

`.env` is git-ignored. Don't put a real key in `.env.example`, which is committed.

## 3. Run it

In development, the API and the frontend run as two processes:

```bash
bun run dev:server     # terminal 1: Go API on http://localhost:3000
bun run dev            # terminal 2: frontend on http://localhost:5173
```

Open **http://localhost:5173**. Vite forwards every `/api` request to the Go server. If port 5173 is busy, Vite picks the next free one and prints it.

On first start Weave creates `.weave-data/db.json` with a demo workspace, *Northstar Engineering*, holding three projects, sample sources, knowledge and pending proposals.

## 4. Try the main flow

1. Open **Atlas Auth Migration → Review Queue** and approve or reject a proposal.
2. Open **Sources → Import Knowledge Source**, paste a short conversation, keep *Automatically run AI extraction* checked, and import. New proposals appear in the review queue after a few seconds.
3. Open **Integrations → Verify Live MCP / REST Connection** and send a live request. The credential switches to *connected*.

## Running in production

Build the frontend and the server binary, then run the binary from the repository root:

```bash
bun run build            # frontend → dist/
bun run build:server     # server → bin/weave (bin/weave.exe on Windows)
./bin/weave
```

The binary serves both the API and the built frontend on port 3000. Read [Security](security.md) before making it reachable from other machines.

## Tests

```bash
bun run test:server      # Go tests (go test ./...)
bun run lint             # frontend type-check
```

## Resetting the demo data

**Settings → Reset Demo Data** in the app, or `POST /api/demo/reset`, replaces the database with fresh demo data. You can also stop the server and delete `.weave-data/db.json`; it is recreated on the next start.
