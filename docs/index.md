# Weave

**One project. Every AI. One shared intelligence.**

Teams now think out loud with several AI assistants at once. The decisions made in a Claude thread, the constraint mentioned in a ChatGPT session, the open question in a Gemini chat — they get lost, and each assistant starts from zero.

Weave collects that knowledge per project, has a person verify it, and serves the verified version back to every AI tool.

## The flow

```
 Sources                 Review queue              Confirmed knowledge        AI clients
 ───────                 ────────────              ───────────────────        ──────────
 Claude chat    ──┐                                                     ┌──>  Claude Desktop
 ChatGPT chat   ──┼──>  AI-extracted proposals ──>  approved by a  ──>  ├──>  Cursor
 RFC / notes    ──┘     (Gemini)                    person              └──>  REST clients
                              ▲                                               │
                              └──────── proposals from AI clients ────────────┘
```

1. **Import a source.** Paste or upload a conversation or document.
2. **Extract proposals.** Gemini proposes knowledge items. Each one quotes the line of the source it came from, has a confidence score, and is checked against existing knowledge for duplicates and contradictions.
3. **Review.** A person approves, edits or rejects each proposal. Nothing becomes confirmed knowledge without a human.
4. **Share.** Connected AI clients read confirmed knowledge over [MCP](api/mcp.md) or the [REST API](api/rest.md). They can also submit proposals, which go back into the review queue.

## Core concepts

| Term | Meaning |
|---|---|
| **Workspace** | A team or account. Contains projects and integrations. |
| **Project** | One body of work, e.g. "Atlas Auth Migration". Knowledge is scoped to a project. |
| **Source** | Imported raw material: a conversation, document or notes. |
| **Proposal** | A candidate knowledge item waiting in the review queue. |
| **Knowledge item** | A reviewed fact, decision, requirement, assumption, constraint, idea or question. Versioned: every edit keeps its history. |
| **Integration** | A credential for one AI client, with per-project access: read, or read and propose. |

Knowledge items carry a **verification level**: `confirmed`, `extracted`, `inferred` or `proposed`. AI clients receive only `confirmed` items unless they ask for more.

## Where to go next

- [Getting started](getting-started.md) — run Weave locally.
- [Connecting AI clients](connecting-ai-clients.md) — give Claude, Cursor or your own agent access.
- [REST API](api/rest.md) and [MCP](api/mcp.md) — reference for client developers.
- [Architecture](architecture.md) — how the pieces fit together.
