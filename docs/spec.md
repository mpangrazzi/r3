# Spec: r3, a terminal PR review tool

The design r3 v1 was built from: the problem, the user stories, and the decisions behind the code. Where it and the code disagree, the code wins; the key table in `internal/tui/keys.go` (listed by `?` in the app) is the reference for keys.

**Vocabulary:** `GLOSSARY.md`. **Decisions:** `docs/adr/0001`–`0010`. **Facts:** `docs/research/2026-12-11-r3-facts.md`.

## Problem Statement

Reviewing a pull request on GitHub is slow and flat. Every navigation is a page load. The diff is ordered alphabetically by file, not by importance. A 300-file PR is a wall where the one function that matters sits between a lockfile and generated mocks. Nothing summarises what the PR is *for*, groups the edits by purpose, or tells the Reviewer which changes made the code measurably more complex. Asking a follow-up question ("who calls this?", "is this tested?", "is this slow?") means leaving the review. Turning an observation into a concrete code change means switching to an editor, checking out the branch, editing, and coming back. And after the Author pushes again, GitHub's "viewed" state is lost or unreliable, so the Reviewer re-reads what they already approved.

## Solution

`r3` is a keyboard-first terminal app, written in Go, that opens a PR instantly from a local clone and presents it by intent:

- **Goal**: one sentence for what the PR is trying to achieve.
- **Code Areas**: about six cross-file groups of Changes, each with a one-line reason it needs attention, ordered by importance. Noise is always last.
- **Changes**: one per modified symbol, with syntax-highlighted diffs, word-level highlights, inline review threads, and **Signals** (before → after complexity, length, nesting and parameter counts against the language's standard linter thresholds).

The deterministic structure appears at once. The LLM-written Overview (the Goal, the Code Areas, and each Change's role) streams in over it when the Reviewer asks (`g` twice), and is cached. From any selection the Reviewer can run an **Insight** (Explain, Impact, Tests, Style, Perf, Bench, Risks, Ask), turn a **Finding** into a **Draft Comment** or an **Edit**, and have the agent make the Edit in the background in an isolated worktree. They review the Edit's diff, then deliver it as a **Suggestion** or a **Commit**. Reviewed marks are tied to content, so after a force-push only what actually changed needs reading again. The Review is submitted without leaving the terminal.

## User Stories

### Opening and navigating

1. As a Reviewer, I want to run `r3 <number|url|owner/repo#number>`, so that a PR opens without visiting GitHub. Outside a matching clone, a URL or `owner/repo#number` opens through a cached bare clone. `r3 <commit>` (a SHA or a range) opens local commits the same way, read-only.
2. As a Reviewer, I want to run `r3` with no arguments and see an inbox with sections for "Requested from you", "Requested from your teams" and "Your PRs", so that I can pick what to review next. A second tab (`tab`) lists recent local commits.
91. As a Reviewer, I want `r3` outside a clone to list the PRs that wait for me, and mine, in every repository, so that I can start from anywhere. It has no local commits, Agent Sessions or Reviewed progress.
3. As a Reviewer, I want to fuzzy-filter the inbox, so that I can jump to a PR by title, author or number.
4. As a Reviewer, I want the PR's structure on screen within 200 ms of opening a PR whose head is already fetched, so that the tool never feels slower than my thoughts.
5. As a Reviewer, I want PR metadata and a progress indicator while the head commit is fetched for the first time, so that a cold open on a big repo isn't a blank screen.
6. As a Reviewer, I want a Goal bar at the top showing the PR's Goal, so that I read every Change knowing what it's meant to achieve.
7. As a Reviewer, I want a left tree of Code Areas that expand to Changes, so that I navigate by purpose instead of by file path.
8. As a Reviewer, I want each Code Area to show a one-line "why it matters", a reviewed/total count, a risk marker, and the number of Signals over threshold, so that I can decide where to spend attention before opening anything.
9. As a Reviewer, I want Code Areas ordered by how much attention they need, with Noise always last, so that I can stop early on low-risk PRs.
10. As a Reviewer, I want every Change to belong to exactly one Code Area, so that "everything reviewed" really means everything.
11. As a Reviewer, I want Noise (lockfiles, generated files, vendored code, pure renames, whitespace-only changes, but never a file whose permissions change) collapsed into one Code Area, so that it never competes with real code. The header counts the Noise I have not read.
12. As a Reviewer, I want each Change to be a modified symbol (function, method, type), falling back to a diff hunk where no symbol applies, so that I review units of meaning, not arbitrary hunks.
13. As a Reviewer, I want vim-like keys (`j/k`, `l/enter`, `h/esc`, `/` search, `?` help, `:` command palette), so that I never reach for the mouse.
84. As a Reviewer, I want the key bar of each view to show that view's main actions in the accent colour (`enter` and, while there is no Overview, `g g` on the Map, `n` in the Diff and `x` on a Change, `c` in code, `s` in the Pending Review, `Y Y` to approve), so that I see what to press next without opening `?`. `?` lists the keys of the view I am in first. `x` does not mark a whole Code Area, because that invites approving what was not read.
14. As a Reviewer, I want `/` to search Change symbols, file paths and diff text, so that I can jump to the thing someone mentioned.
15. As a Reviewer, I want the code pane to show a syntax-highlighted diff with word-level highlighting of what changed inside each line, so that small edits in long lines stand out. No character hides: a control character shows as its picture (␛), and an invisible or bidirectional one as ␦, so that what I read is what the file holds. An added line with an escape, a bidirectional or a zero-width character gets a risk marker.
16. As a Reviewer, I want to expand a Change's diff to the whole enclosing function and then the whole file, so that I can see context without leaving r3.
17. As a Reviewer, I want one key to open the current line in `$EDITOR` inside the PR worktree, so that I can dig deeper with my own tools.
18. As a Reviewer, I want to toggle a side-by-side diff with `s` when the terminal is wide enough, so that I can compare old and new for heavily rewritten code.
19. As a Reviewer, I want risk markers on Changes that touch sensitive areas (auth, migrations, SQL, concurrency), so that they stand out even inside a low-ranked Code Area.

### Review progress

20. As a Reviewer, I want to mark a Change as Reviewed with `x`, so that I can track progress through a large PR.
21. As a Reviewer, I want `n`/`N` to jump to the next/previous unreviewed Change, skipping Noise, so that working through a review is one key per step.
22. As a Reviewer, I want Reviewed marks to survive rebases and force-pushes when a Change's content didn't change, so that I never re-read approved code.
23. As a Reviewer, I want a Reviewed mark to clear automatically when the Author changes that Change's content, so that I can't miss a modification.
24. As a Reviewer, I want a "new since my last review" filter, so that a re-review shows only what changed. `u` shows the unreviewed Changes. That equals "new or changed since my last review", because a Reviewed mark is keyed by content and place, and clears on any change to either (ADR 0005). A symbol I had Reviewed before it changed is tagged `↻`, "changed since you reviewed it".
25. As a Reviewer, I want overall and per-Code-Area progress counts, so that I know how much is left.

### Signals

26. As a Reviewer, I want each Change to show before → after Signals (cyclomatic complexity, cognitive complexity, function length, nesting depth, parameter count), so that I can see whether the PR made code measurably harder to read.
27. As a Reviewer, I want Signals over their threshold to stand out and the rest to stay quiet, so that the screen isn't covered in numbers.
28. As a Reviewer, I want thresholds to follow each language's standard linter (Go, Python, TS/JS), so that r3 agrees with what our linters would say.
29. As a Reviewer, I want to see where a threshold comes from (`?` on a badge), so that I can trust it or dismiss it.
30. As a Reviewer, I want r3 to count each metric the way that language's standard tool counts it, so that the numbers match my CI.
31. As a Reviewer, I don't want a single "score", so that I'm not misled by an opaque average.

### Goal and Code Areas (LLM)

32. As a Reviewer, I want the Overview (Goal, Code Areas, Change roles) shown from the cache when a PR opens, and written only when I ask for it with `g` twice or new analysis settings in `G`, so that opening a PR costs nothing and an easy PR never runs a model. The first `g` says that the second writes all three levels.
33. As a Reviewer, I want the deterministic view to be usable while the LLM works, and replaced in place when results arrive, so that I never wait.
34. As a Reviewer, I want Goal and Code Areas cached per head commit, so that reopening a PR is instant and costs nothing.
35. As a Reviewer, I want a huge PR to still get a Goal and Code Areas (from a compact digest of its Changes), with a note if part of the PR didn't fit and on each Change the model did not see, so that large PRs aren't second-class.
36. As a Reviewer, I want Changes the LLM didn't place to land in an "Other" Code Area, so that nothing disappears.
37. As a Reviewer, I want r3 to keep working without the `claude` CLI (deterministic view, LLM features greyed out with the reason), so that a missing tool never blocks a review.

### Insights

38. As a Reviewer, I want `space` to open an Insight menu scoped to my selection (a Change, a Code Area or the whole PR), so that follow-up analysis is one key away.
39. As a Reviewer, I want an **Explain** Insight, so that I understand unfamiliar code and why it is part of this PR.
40. As a Reviewer, I want an **Impact** Insight listing callers and usages of the changed symbols, so that I can judge the blast radius.
41. As a Reviewer, I want a **Tests** Insight that says whether the Change is covered and can run the tests that exercise it, so that I don't have to guess.
42. As a Reviewer, I want a **Style** Insight that runs the repo's own linters restricted to changed lines and checks the repo's conventions, so that I get Style Findings about this PR, not the whole codebase.
43. As a Reviewer, I want a **Perf** Insight that runs linters' performance rules and an LLM pass for hot-loop allocations, N+1 queries, quadratic algorithms and missing cancellation, so that performance regressions are caught in review.
44. As a Reviewer, I want a **Bench** Insight (Go) that runs the benchmarks covering the changed symbols on base and head and shows benchstat's comparison, with an estimated duration up front, so that I get measured performance changes rather than guesses.
45. As a Reviewer, I want a **Risks** Insight for bugs, edge cases and security, so that I get a second pair of eyes.
46. As a Reviewer, I want a free-form **Ask**, so that I can ask anything about the selection.
47. As a Reviewer, I want Insights to run in the background with visible progress, so that I can keep reviewing.
48. As a Reviewer, I want Findings shown in a bottom drawer, each anchored to code, so that I can jump to the line it is about.
49. As a Reviewer, I want one key to turn a Finding into a Draft Comment and another to turn it into an Edit, so that analysis becomes action instantly.
50. As a Reviewer, I want Insight results cached by the Change's content, so that returning to a Change, even after a rebase, shows previous Findings instantly.
51. As a Reviewer, I want to confirm once per head commit before r3 runs any of the PR's code (tests, benchmarks, linters), with a louder warning for forks, so that reviewing a PR never silently executes a stranger's code.

### Edits

52. As a Reviewer, I want to select lines, a Change or a Code Area, press `e` and type an instruction, so that the agent makes the code change for me.
53. As a Reviewer, I want Edits to run in the background, several at once, so that I can keep reviewing while they work.
54. As a Reviewer, I want a notification when an Edit is ready, and to review its diff before accepting or discarding it, so that nothing lands unseen.
55. As a Reviewer, I want to retry an Edit with a refined instruction, so that a near miss doesn't need to start over.
56. As a Reviewer, I want an accepted Edit that no longer applies (because an earlier accepted Edit touched the same lines) to be flagged as a conflict to re-run, so that Edits never silently merge badly.
57. As a Reviewer, I want to deliver an accepted Edit as a Suggestion attached to my pending Review, so that the Author can apply it with one click.
58. As a Reviewer, I want r3 to tell me when an Edit can't be a Suggestion (multiple files, or lines outside the diff) and offer Commit instead, so that I don't get an API error.
59. As a Reviewer, I want to deliver accepted Edits as one Commit pushed to the PR branch, with an LLM-drafted message I can edit, so that bigger fixes land directly.
60. As a Reviewer, I want r3 to never force-push and to stop, re-fetch and show me what's new if the branch moved, so that I never overwrite the Author's work.
61. As a Reviewer, I want r3 to detect when I can't push (no "allow edits from maintainers", or an organization-owned fork) and offer only Suggestions with the reason, so that I don't find out by failing.

### Comments and the Review

62. As a Reviewer, I want existing review threads shown inline under the lines they're on, so that I don't duplicate others' comments.
63. As a Reviewer, I want to reply to and resolve threads from r3, so that the discussion doesn't need the browser.
64. As a Reviewer, I want to write a Draft Comment on a line or a range with `c`, so that I can comment while reading.
65. As a Reviewer, I want Draft Comments and Suggestions kept locally until I submit, surviving a crash or restart, so that I never lose review work. Two r3s on the same PR (say, the TUI and `r3 serve`) keep each other's Draft Comments and Reviewed marks. What the other one did comes in with the next save, and with `P`, `Y`, `M` and the submit; when it changed what would go to GitHub, r3 shows that and asks again.
89. As a Reviewer, I want a Draft Comment to stay on the code I wrote it about when the Author pushes, so that the Author never reads it on another line. When those lines changed, or left the diff, it is lost: r3 shows it in `P` with the code it was on, and submits nothing until I move it to the summary (`m`) or delete it. A Review goes to the head on my screen.
90. As a Reviewer, I want `ctrl+r` to bring in what the Author pushed and others wrote while I read, so that I need not reopen the PR. It moves the PR worktree to the new head, so r3 refuses while an Insight, the Overview, an Edit, a delivery or a submit runs, and while an accepted Edit waits for delivery.
66. As a Reviewer, I want to submit everything as one Review with a verdict (approve, request changes, comment) and a summary, so that the Author gets a single notification.
83. As a Reviewer, I want `Y` twice to approve the PR with my pending Review, and `M` twice to approve and merge it with my default merge method, only at the head I saw, so that an easy PR takes two keys. If the Review has a summary, both open it first: nothing goes to GitHub that r3 did not show me. On my own PR, `M` merges without approving, and asks me to submit any Draft Comments first.
92. As a Reviewer, I want to see the PR's Status on GitHub (checks, conflicts, review decision, a newer head) in the header, and on the first `Y` or `M` what speaks against going on, with the number of unread Changes, Noise included, so that I don't approve a PR that fails or that I have not read. Not knowing the Status says nothing and stops nothing.
93. As a Reviewer, I want `i` to open About, with the PR's whole description, its conversation and the review threads on files outside the diff, so that I know what was already said before I write.
67. As a Reviewer, I want to see all pending Draft Comments before submitting, so that I can edit or drop any of them.

### Robustness and operations

68. As a Reviewer, I want PRs with 1,000 files and 50,000 changed lines to open and scroll smoothly, so that big refactors are reviewable.
69. As a Reviewer, I want r3 to stop with the exact fix command when `git` or `gh` is missing or not logged in, so that setup is self-explanatory.
70. As a Reviewer, I want worktrees of merged or closed PRs pruned automatically, so that r3 doesn't fill my disk.
71. As a Reviewer, I want my Reviewed marks and unsent Draft Comments stored separately from disposable cache, and never deleted automatically, so that clearing the cache is always safe.
72. As a Reviewer, I want `--model`, `R3_MODEL` and `--no-llm`, so that I control cost and model without a config file.
73. As a Reviewer, I want r3 never to modify my own working tree or current branch, so that I can review while in the middle of my own work. The one exception is Agent Session worktrees under `.claude/worktrees/`, which git ignores and which leave my files and branch alone (ADR 0010).

### Presets and Agent Sessions

74. As a Reviewer, I want to save my own review instructions as named Presets (Markdown files that may name my skills as `/name`), so that my favourite way of reviewing is one key away. Repositories may also check team Presets into `.r3/presets/`, read only from the trusted base commit and never from an untrusted PR head. Precedence is user State, then repo `.r3/presets/`, then built-in defaults.
75. As a Reviewer, I want `A` on an open PR to show a Preset's prompt, let me edit it or add instructions for this PR only, and start it as a Claude Code background session in a worktree of its own, so that a long review runs on several PRs at once and survives quitting r3.
76. As a Reviewer, I want to see each session's state and progress (its task list, what it is doing now) in the panel, every PR's sessions in one view (`tab`, or `ctrl+a` in the Inbox) with the ones that need me first, a notice when one finishes or needs me, and `a` to attach to one, so that I can keep track of reviews on many PRs and answer them without leaving r3.
77. As a Reviewer, I want a session's page that takes it from review to delivery in four visible steps (Review, Decide, Fix, Send), with each Finding worded as a human-sounding comment in my comment style and shown with its code, so that I always know where a session stands and what key moves it on.
78. As a Reviewer, I want removing a session to take two `x`, the first saying what goes (its unpushed fixes included), and the second to delete it everywhere: off `claude agents`, its worktree, its Claude Code conversation and task list, and r3's cache of its Findings, so that I never lose an agent's work by accident and a removed session leaves nothing behind but the PR's Review History.
79. As a Reviewer, I want a review to only report, to mark each Finding comment, fix or skip, `F` to send the ones marked fix back to their session (test-first for bugs, one commit per Finding), and `S` to send comments to my pending Review and fixes to the Deliver pane, to push as a Commit or add as Suggestions, so that I choose what gets fixed and review every fix before it reaches the PR.
81. As a Reviewer, I want a later Agent Session on a PR to start from the Review History (each earlier Finding commented on, fixed or skipped, with one Decision per Finding), even after the earlier sessions are removed, so that a second review round checks what was done and does not raise what I skipped.
82. As a Reviewer, I want every Agent Session to try to disprove each of its findings before it reports them, so that I read fewer false alarms.

85. As a Reviewer, I want `r3 learn` to draft my Review Skill from my own past review comments, each rule with at least three of them from three PRs behind it, and to propose later changes as Lessons I accept one by one, so that an agent reviews the way I do and I can read, edit and undo what it learned.
86. As a Reviewer, I want r3 to say which repositories it reads and who receives my comments before it sends them, to write nothing without my yes, and `r3 learn --forget` to delete all it learned, so that I stay in control of it.
87. As a Reviewer without enough comments or plugins, I want a standard Review Skill and five short questions, and a Preset `mine` that runs my Review Skill or the standard one, so that r3 is useful from the first PR.
88. As a Reviewer, I want the Overview to apply my own rules, those of this repository first, and to end a Code Area's ⚑ note with `Your rule:` and the check to make when its diff gives a reason, so that a rule I accepted helps me on the Map without an extra run. A changed rule never hides a cached Overview or starts a run.

### Highlights

80. As a Reviewer, I want the model to highlight a few words in the Goal, Code Areas, Change roles and Findings (bold for the key term, green for safe, yellow for needs a look, red for a bug, breaking change or security problem), so that I can scan its text; a Finding I turn into a Draft Comment or an Edit keeps the bold and loses the colours.

## Implementation Decisions

### Architecture

- **Single Go binary `r3`**, Go ≥ 1.26. Stack: Bubble Tea v2 and Lip Gloss v2 (`charm.land/...`), chroma v3 for highlighting, official `go-tree-sitter` pinned to a commit with per-language grammar modules (Go, Python, JavaScript, TypeScript, TSX), go-gitdiff to parse `git diff` output. External tools are invoked as subprocesses: `git`, `gh` (REST and GraphQL via `gh api`, so auth is gh's), `claude`, and the repo's own linters and test runners.
- **Deterministic first, LLM overlay** (ADR 0002). Every LLM result is an overlay on a model that is already complete and usable without it.
- **Local clone + cached worktree per PR** (ADR 0001), fetched from `pull/N/head`. The user's own working tree is never touched. On a first open the diff shows once the head is fetched, and the worktree comes after: the header says it is being made, or that it could not be. A worktree without its path is the one state in which a command could run in the Reviewer's own checkout, so whatever runs a command or a model for a PR refuses an empty folder.
- **Isolated agent runs** (ADR 0003): Edits always, and analysis by default, run through `claude -p`; the Overview and most Insights may instead go to an HTTP provider (ADR 0008), and everything may go to `codex`, or the Overview and most Insights to `agy`, both run outside the worktree (ADR 0009). Every `claude -p` job uses `--restricted --setting-sources user --strict-mcp-config`, `--output-format json`, a fixed per-job tool set in `--tools` and `--allowedTools` (analysis: `Read, Grep, Glob`; `r3 learn`: none; Edits: plus `Edit, Write` with `--permission-mode acceptEdits`; never `Bash`), process working directory = the relevant worktree, and `--json-schema` where output is structured. The result is read from `structured_output` only when `subtype == "success"`.

### Modules (deep modules, small interfaces)

1. **Repo**: owns git. Find the clone, fetch a PR head, create, reuse and prune worktrees (PR worktrees and per-Edit temporary worktrees), produce the base…head diff and blob contents, apply a patch, commit and push (never force). Interface is in PR terms ("worktree for PR N at SHA", "diff", "apply patch", "push commit"), not git terms.
2. **GitHub**: owns `gh`. PR metadata (including head repo owner type and `maintainer_can_modify`), its Status (a query of its own: `gh` fails a whole query when a token may not read one field, such as the checks), inbox searches (`user-review-requested:@me`, `review-requested:@me`, authored), review threads via GraphQL (read with resolved state, reply, resolve), pending Review with comments and Suggestions, submit with verdict, merge (`gh pr merge --match-head-commit`).
3. **Analysis** (pure, the core): takes a diff plus base and head blobs and returns the deterministic **Review model**: Changes (symbol identity, kind, lines with word-level spans, content hash), Signals per Change, Noise classification, risk markers, fallback Code Areas (by package/directory) and deterministic order (public API > logic > tests > config/docs > Noise, size as tiebreak). Parses in parallel; results can stream.
4. **Agent**: owns `claude -p`. Three job kinds: *Overview* (Goal + Code Areas from a digest), *Insight* (Findings for a selection), *Edit* (instruction + scope → changes in a temporary worktree). Handles isolation flags, schemas, cost and turn caps, cancellation, and unavailability (degraded mode).
5. **Insights**: the catalog and its runners live in `internal/agent` (`Insights`, `InsightJob`, `LintPlan`/`RunLinters`, `FindTests`, Bench); the TUI only dispatches on each entry's typed `Backend`. LLM-backed (Explain, Impact, Risks, Ask, the LLM half of Perf and Style) through Agent. Command-backed (Style and Perf linters on changed lines, Tests run, Bench via `go test -bench -count=10` on base and head, then benchstat CSV) behind the run-PR-code consent (ADR 0007). All return Findings anchored to file and line.
6. **Store**: two roots. *Cache* (`~/Library/Caches/r3`, XDG on Linux): cached bare clones (`clones/<owner>/<repo>.git`), PR worktrees, cached symbol-level Reviews (`reviews/<owner>/<repo>/`), Overview by head SHA, Insight results by (Insight, prompt, Change content hash, provider), Bench by (base SHA, head SHA), and highlight cache by blob SHA. *State* (`~/Library/Application Support/r3`, `~/.config/r3` on Linux): Reviewed marks by content hash (with the place, file and symbol of each), unsent Draft Comments and Suggestions, consent records, each PR's Review History, the record of its submitted Reviews (`record/<owner>/<repo>/<pr>.json`, ADR 0011), the analysis settings (`settings.json`) and the Reviewer's prompts (`prompts/`), both edited with `G`, and what `r3 learn` wrote (`learn/`, every version included). State is never auto-deleted. Drafts, marks and records are written under a lock on their folder, and merged with what another r3 wrote since they were read (`app.SyncDraft`, `app.SyncMarks`).
7. **TUI**: Bubble Tea app with two screens. *Inbox* (PRs and local commits). *Review* with two tabs: the *Map* (Code Areas and how they connect) and the *Diff* in the Split layout: header + Goal bar; left Code Area → Change tree; right code pane; bottom Insight/Edit drawer; status line; plus help overlay, command palette, side-by-side toggle, Edit queue indicator. `internal/app` holds the use cases the TUI calls (open a PR, Overview, drafts, Reviewed marks, consent, settings), so the TUI stays rendering and keys.

### Contracts

**Review model** (trimmed):

```go
type Signal struct{ Metric string; Before, After, Threshold int } // Before==0 for added symbols
type Change struct {
    ID       string   // content hash: symbol identity + normalized diff lines (ADR 0005)
    Symbol, File, Kind string // Kind: added | modified | deleted | renamed
    Risk     bool
    Signals  []Signal
    Lines    []Line   // context / add / del, old+new numbers, word-level spans
}
type Theme struct{ Title, Why string; Noise bool; ChangeIDs []string } // a Code Area
type Review struct{ Goal string; Themes []Theme; Changes map[string]*Change }
```

**Overview job** input is the Reviewer's own rules, if any (at most 20, of up to 300 characters), and a digest: PR title and body, then per non-Noise Change its ID, symbol signature, file, kind, stats, Signals and first ~20 diff lines. Risky Changes go in first, then by rank, up to a hard token cap; the prompt says how many did not fit, and each of those gets the role "Not seen by the model", cached with the Overview. Each Change's digest heading is its ID alone. Output schema: `{goal: string, themes: [{title, why, change_ids: [string]}]}`, ordered by attention, with `change_ids` items an `enum` of the IDs the digest lists (the enum counts against the token cap). Post-processing enforces the partition: each entry's first word is its ID, unknown IDs are dropped, duplicates keep their first assignment, an unassigned Change joins the Code Area holding most of its directory siblings, and goes to "Other" only when no sibling was placed. Noise is appended last.

**Thresholds** (built in for v1; repo config overrides deferred):

| Metric | Go | Python | TS/JS |
|---|---|---|---|
| Cyclomatic | 15 (golangci-lint recommends 10–20; default 30) | 10 (ruff C901) | 20 (eslint `complexity`) |
| Cognitive | 15 (Sonar) | 15 (Sonar / complexipy) | 15 (sonarjs) |
| Length | 60 lines / 40 statements (funlen) | 50 statements (pylint) | 50 lines (eslint) |
| Nesting | 5 (revive max-control-nesting) | 5 (pylint) | 4 (eslint `max-depth`) |
| Parameters | 8 (revive argument-limit) | 5 (pylint max-args) | 3 (eslint `max-params`) |

**Counting rules** follow the standard tool per language (gocyclo, funlen, revive for Go; ruff C901 and pylint for Python; eslint for TS/JS). Cognitive complexity uses the SonarSource model everywhere. The precise per-tool rules are in the research file §1b. A Signal is "over" when After > Threshold. It is flagged prominently in the tree and counted on its Code Area only when the PR *raised* it: over and After > Before. A function that was already over by the same amount stays quiet in the tree and dim in the code pane header, so the Reviewer is never asked about complexity this PR did not cause.

**Suggestion eligibility**: one file, one contiguous block of lines, all on the RIGHT side (`side` and `start_side` RIGHT), every line a line of the PR diff (added or context) and the whole block inside a single hunk. A deletion Edit (empty suggestion) qualifies. Otherwise the Edit can only be delivered as a Commit. Evidence (spike 2026-12-13, `docs/research/2026-12-13-suggestion-placement-spike.md`): GitHub rejects a pending-review comment whose `line` or `start_line` is outside the diff with 422 `Line could not be resolved`. It accepts a range spanning two hunks, and LEFT-side and empty suggestions. r3 stays stricter than the API on spanning ranges and LEFT, because the Reviewer would be replacing unseen lines or the Suggestion may not be applicable. Applicability was not verified.

**Commit eligibility**: the Reviewer has push access, and either the head repo is the base repo, or `maintainer_can_modify` is true and the fork is user-owned.

**Keys** (every key is a row of the key table in `internal/tui/keys.go`, which `?` lists and `:` fuzzy-matches): `tab` Map / Diff · `j/k` move · `l/enter` in · `h/esc` out · `d` full diff of Noise · `+` expand · `s` side-by-side · `z` zoom code pane · `T` cycle colors · `{`/`}` previous/next PR in a stack · `o` open in `$EDITOR` (or `$VISUAL`, from Diff, Code Area, or Pending Review) · `O` open on GitHub · `i` About · `>` next unresolved thread · `g` twice: write the Overview (Goal, Code Areas, Change roles) · `G` analysis settings (model, effort, Goal and Code Areas prompts, applied mid-session, and the Insight, Edit and commit message prompts, in `$EDITOR`; all saved in the State root) · `x` Reviewed · `n/N` next/prev unreviewed (or search hit) · `u` new-only filter · `c` comment · `S` suggest a change · `v` select range · `P` pending review (`e` edit, `x` delete, `s` submit) · `Y` twice approve · `M` twice approve and merge · `r/R` reply/resolve · `space` Insights drawer · `w` widen scope · `[`/`]` Findings · `1`-`8` run an Insight (`8` Ask also takes `/skill args`) · `ctrl+x` cancel Insights · `f`/`C` Finding to Edit / Draft Comment · `e` Edit · `E` next Edit · `a` accept · `X` discard · `t` retry · `D` deliver accepted Edits (`tab` Suggestion or Commit, `X` discard, `enter` deliver) · `A` Presets and Agent Sessions (`enter` show a Preset's prompt, then `enter` start, `e` edit in `$EDITOR`, `i` note for this PR; on a session `enter` its page (`c`/`f`/`s` decide, `e` edit, `d` a fixed Finding's Fix or its code, `F` fix, `S` send), `a` attach, `x` remove; `n` new Preset; `tab` every PR's sessions, where `enter` opens a session's PR; `ctrl+a` in the Inbox) · `/` search · `:` palette · `?` help · `q` quit.

### Performance budgets

- First paint of a fetched PR in under 200 ms. 1,000 files / 50k lines must stay interactive, with frames under 16 ms.
- Only visible rows are rendered and highlighted. Highlighting runs lazily per blob, cached by blob SHA, and stops after the last visible line.
- Parsing and Signal computation run in a worker pool and stream into the model. The tree is usable before analysis finishes.
- All network and agent work runs off the UI loop.

## Testing Decisions

A good test drives r3 through a public seam and asserts on what the Reviewer would see or what reaches the outside world. It never asserts on internal structure. There are **two seams**:

1. **App seam (primary).** Build the TUI model against a real temporary git repository (fixture repos built in the test: base commit, PR head commit, optional force-push), with **fake `gh` and fake `claude` executables placed first on `PATH`**. The fakes return canned JSON per request and record every invocation and its arguments. Tests send key messages and assert on the rendered frame (plain text, colour stripped) and on recorded calls, e.g. "submitting the Review sent one create-review call with 2 comments and 1 suggestion", "the Overview run included `--setting-sources user`", "no `--force` push ever happened". This seam covers navigation, Reviewed marks across force-push, degraded mode, caching, Insights, Edits, delivery and the inbox.
2. **Analysis seam.** Analysis is a pure function from (diff, base blob, head blob) to the Review model, so it gets table-driven tests. For Signals, cases are taken from each reference tool's own test data where possible, so r3's numbers are checked against gocyclo, funlen, ruff, pylint and eslint, not against our own reading of them. Noise classification, symbol extraction, content hashes (stable under line moves, changed by content edits) and ordering are tested here too.

Plus:

- **Performance tests**: a generated 1,000-file / 50k-line fixture asserting first paint and scroll frame time budgets. Run in CI as benchmarks with thresholds.
- **Spikes** produce written findings (in `docs/research/`), not tests: agent isolation, and GitHub suggestion placement.

## Out of Scope (v1)

- Forges other than GitHub (GitLab, Bitbucket).
- A config file and repo-specific threshold overrides from linter configs (planned for v2).
- Coverage of changed lines (planned for v2, from CI uploads).
- Bench for languages other than Go.
- Sandboxing PR code execution beyond consent.
- Any aggregate "score".
- LLM providers other than `claude -p` and `codex` for Edits. HTTP providers and `agy` run the Overview and the Insights that need no repository access (ADR 0008, ADR 0009).
- Mouse-first interaction (mouse may work incidentally; keyboard is the contract).
- Writing PR descriptions or opening PRs. r3 merges only on `M` twice, at the head the Reviewer saw (story 83).

## Further Notes

- **Agent isolation is verified by a spike, not assumed** (`docs/research/2026-12-12-agent-isolation-spike.md`): a hook and an MCP server planted in a PR worktree do not run under r3's flags. `--bare` is planned to become the default for `-p`, so r3 passes its flags explicitly; re-run the spike's script on CLI upgrades.
- The remaining agent risk is prompt injection from the PR's code or `CLAUDE.md`. With read-only analysis tools, the worst case is a misleading Finding, and Edits are always reviewed before acceptance.
- Most linter rules behind the thresholds are off by default in their own tools. "Default" here means "the documented value once enabled". The `?` badge help must say this honestly.

### Known limits (v1)

- It is not proven that a learned Review Skill finds more than the standard one.
- `r3 learn` reads the last 50 Reviews of a PR and 100 comments of a Review, on at most 1,000 PRs of a repository, and sends the newest comments that fit in 120 KB. It does not remember a refused Lesson. Its checks for commands, tools, files and names in a rule match patterns, so the Reviewer's yes is the real gate. After a repository is renamed, a clone under a name `r3 learn` has not seen gets that repository's rules only after `r3 learn` runs in it.
- The record of submitted Reviews (ADR 0011) holds an Insight's Findings only if they were on show in the r3 run that submits. What an earlier run showed is forgotten, except in a Draft Comment, which keeps its origin; `r3 serve` never sees the TUI's.
- An Edit accepted before a restart no longer knows its Finding, so the record does not say whether it was then delivered or discarded.
- The record counts an Agent Session's Fix sent to the Deliver pane as fixed even if its Edit is discarded there, as the Review History does.
- The record knows a Finding by its file, line and text. After a push that moves its line, a cached Finding counts as new: one skipped before can come back as not looked at, and one with a Draft Comment from before the push can be listed twice.
- A comment edited on GitHub after it was posted no longer matches the record, so it passes for the Reviewer's own words.
- The Review History records a Finding as commented once its Draft Comment is in the pending Review, and as fixed once its Fix is an accepted Edit. It does not follow the Draft Comment to submission or the Edit to delivery, so a comment deleted in `P` or an Edit discarded still counts. A later session re-checks commented and fixed Findings against the code, which bounds the harm.
- Noise goes by names, attributes and text, so it can be wrong both ways:
  - `vendor/` at the root is vendored; deeper down only when it holds a module host (`vendor/github.com/`) or `modules.txt`. `-linguist-vendored` and `-linguist-generated` in `.gitattributes` take such files out again, but not lockfiles. Of the patterns with `**`, only one that ends in `/**` is understood. r3 reads the base's root `.gitattributes` alone, so a PR cannot hide its own Changes, and a rule it adds counts from the next PR on.
  - A "Code generated … DO NOT EDIT" header in the first five lines is believed, also one the PR adds.
  - Whitespace-only is Noise only in languages where spacing means nothing (Go, JavaScript, TypeScript, Java, Kotlin, Swift, Scala, Rust, C, C++, C#, CSS, JSON, Protocol Buffers). The lines must be the same, in the same order, with the same text inside quotes. Below a line that may open a string of several lines, or a `<pre>`, spacing always shows. Elements that CSS makes show their spaces are not known.
- When a file holds several symbols of one name (Python overloads, a JavaScript getter and its setter), their edits are one Change without Signals, because r3 cannot tell which one changed. A Python property's setter and deleter are symbols of their own (`Box.x.setter`). In JavaScript and TypeScript, functions under `export default`, `exports.x =` and in an object outside any function are symbols; callbacks belong to the Change around them.
- No test discovery for TypeScript or JavaScript: the Tests Insight finds Go and Python tests only.
- On a cold open, symbols arrive in one pass. The hunk-level tree shows first, then the whole symbol-level Review replaces it; parsing does not stream per file. A warm reopen for the same base and head commits loads the cached symbol-level Review directly.
- Side-by-side view places a thread after the paired block of lines it belongs to, not under its exact row. It ignores `+` expansion, highlights every line of the Change rather than only the visible ones, and has no `v` range selection.
- A Change moved between two places whose nearest unchanged lines read the same keeps its Reviewed mark. Only symbols are tagged as changed since they were Reviewed: a hunk's name holds its line number, so an edited hunk just shows as unreviewed.
- A Draft Comment is lost, not moved, when its file was renamed in the push, when a line was added inside the range it covers, or when its range crosses a hunk break, which only an older r3 allowed. Between lines that read the same, git decides which one moved.
- One Draft Comment edited in two r3s at once stays in both versions. Two r3s that submit at once, the second before GitHub has answered the first, can still post the same comments twice: nothing locks GitHub. When GitHub's answer to a submit gets lost, r3 asks what became of the Review, and again before the next submit; after a restart it no longer knows to. If the answer to starting the Review is what got lost, GitHub can keep a pending review that only github.com shows, and refuses another until you submit or delete it there.
- Reviewed marks are keyed by symbol-level content hashes, so on a cold open `x`, `n`/`N` and `u` wait for the symbol pass (about 450 ms after first paint on the 1,000-file fixture, measured 440 to 475 ms). A warm reopen for the same base and head commits loads the cached symbol-level Review directly and skips the symbol pass.
- The highlight cache is per line of text, not per blob SHA. It is emptied when another PR opens from the Inbox and dropped whole when it passes 20,000 lines; the large-PR heap test (64 MiB ceiling) checks it.
- Agent Session Findings take their line numbers from the PR worktree at the current head, not from the session's worktree, which may hold its own fixes. They are read once per session and cached with that head; when they are sent on, they follow their lines to the current one, or join the summary.
- A fix is matched to its Finding by the `Fix N: ` its commit subject starts with; a commit the session words otherwise does not show on the page. Fixes are applied to the PR worktree in Finding order on `S`; one made on top of another the Reviewer did not send may not apply.
- r3 polls `claude agents` every 3 seconds while the panel is open or a session is running or needs the Reviewer; otherwise with the Inbox's 30-second poll and `ctrl+r`.
- Session progress comes from Claude Code's transcript (`~/.claude/projects/*/<session>.jsonl`), which is not a published format: when r3 cannot read it, a session shows its state without progress. The task list is only as good as the agent keeps it.
- Mouse panel sizes stay in memory for the session and reset on restart. Multi-line mouse selection in the diff pane copies the visible gutter along with the code, and hidden characters as the pictures shown for them. Suggestions start from the file's own bytes.
- Zero-width joiners and left-to-right and right-to-left marks stay as they are, because emoji and Arabic, Persian and Hebrew text need them. In the browser, a text box shows what it holds unchanged.
- A diff line where a colour would start inside an emoji of several characters shows without colours.
