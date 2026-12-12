# r3: plan index

Everything decided so far, and where it lives.

| What | Where |
|---|---|
| Domain vocabulary (Goal, Theme, Change, Noise, Signal, Insight, Finding, Edit, Suggestion, Draft Comment, Review, Reviewed) | `GLOSSARY.md` |
| Hard-to-reverse decisions | `docs/adr/0001`–`0007` |
| Fact check against primary sources (thresholds, `claude -p`, GitHub APIs, libraries, benchstat) | `docs/research/2026-12-11-r3-facts.md` |
| Layout prototype (throwaway; winner: **A · Split**) | `prototype/layout/` (`go run .`, `[`/`]` to switch layouts) |
| Spec | `.scratch/r3/spec.md` |
| Tickets | `.scratch/r3/issues/01`–`19` |

## ADRs

1. Run inside a local clone; review in a dedicated worktree (GitHub only).
2. Deterministic view first; the LLM overlay streams in and never blocks.
3. `claude -p` is the only agent backend, isolated from the PR's own config (`--setting-sources user --strict-mcp-config`, tool allowlists, never `Bash`).
4. A Change is a symbol, found with tree-sitter (official bindings, cgo).
5. Reviewed marks are keyed by content hash, not position.
6. Each Edit runs in its own temporary worktree; never force-push.
7. Ask once per head SHA before running the PR's code.

## Ticket graph

```mermaid
graph LR
  01[01 Walking skeleton] --> 04[04 Symbol Changes]
  01 --> 05[05 Noise]
  01 --> 13[13 Threads]
  01 --> 17[17 Inbox + pruning]
  01 --> 19[19 View extras]
  04 --> 06[06 Signals]
  04 --> 07[07 Ordering + risk]
  05 --> 07
  04 --> 08[08 Reviewed marks]
  02[02 Spike: agent isolation] --> 09[09 Goal + Themes]
  04 --> 09
  05 --> 09
  09 --> 10[10 Insight drawer]
  10 --> 11[11 Command Insights + consent]
  11 --> 12[12 Bench]
  13 --> 14[14 Draft Comments + Review]
  10 --> 15[15 Edits]
  14 --> 15
  03[03 Spike: suggestion placement] --> 16[16 Edit delivery]
  15 --> 16
  06 --> 18[18 Large-PR perf]
  14 --> 20[20 Code-pane cursor]
  19 --> 20
  08 --> 18
```

**Frontier now:** 01, 02, 03. After 01: 04, 05, 13, 17, 19 in parallel.

## Test seams

1. **App seam (primary):** the real TUI model + a real temporary git repo + fake `gh`/`claude` executables on `PATH` that return canned JSON and record calls. Drive with keys; assert on the plain-text frame and on recorded calls.
2. **Analysis seam:** a pure function (diff, base blob, head blob) → Review model. Table-driven; Signal cases taken from the reference linters' own test data.

## How to build it

- One ticket at a time: `/implement` with the ticket file, `/clear` between tickets.
- Or all at once: `/implement-spec` on `.scratch/r3/spec.md`, which runs the frontier in parallel on one integration branch.
- After the build: `/retro`.

## Still open

- The two spikes (02, 03) may change ADR 0003 and the Suggestion eligibility rule. Both must land before tickets 09 and 16 respectively.
- No issue tracker is configured; these local files are the tracker. Run `/setup-matt-pocock-skills` to move to GitHub Issues later.
- Nothing is committed yet. The prototype belongs on a `prototype/layout` branch, not on `main`.
