# How r3 works

r3 builds the review from git first and adds LLM results on top.

## Design decisions

- r3 fetches `pull/N/head` into a cached git worktree and reads diffs and files from git. It calls the GitHub API only for PR details, threads, and submitting the Review ([ADR 0001](adr/0001-local-clone-and-worktree.md)).
- The first time you open a PR, r3 shows its diff as soon as the head is fetched, and makes the worktree meanwhile. Until it is there, or when it cannot be made, you can read, comment and submit; the Insights, the Edits, the editor and a model that reads the repository wait. Nothing ever runs in your own checkout instead.
- r3 shows the view built from the diff first and adds the LLM results as they arrive. The UI never waits for the LLM ([ADR 0002](adr/0002-deterministic-first-llm-overlay.md)).
- A Change is a symbol. r3 finds it by parsing both sides of each file with tree-sitter, for Go, Python, JavaScript, TypeScript, and TSX. For other files it falls back to diff hunks ([ADR 0004](adr/0004-change-is-a-symbol-via-tree-sitter.md)).
- A reviewed mark is stored under a hash of the Change's content, with a hash of the lines around the edit. The mark survives a rebase and clears when the content changes or moves ([ADR 0005](adr/0005-reviewed-marks-keyed-by-content-hash.md)).
- codex and agy never run inside the PR's worktree, because both would start the PR's own MCP servers there ([ADR 0009](adr/0009-codex-and-agy-cli-backends.md)).
- Each Edit runs in its own temporary worktree. r3 never force-pushes ([ADR 0006](adr/0006-each-edit-in-its-own-worktree.md)).
- A Preset runs as a Claude Code background session in a worktree of its own inside your clone. `claude agents` and `claude attach` manage it, and r3 drafts comments from a fork of it ([ADR 0010](adr/0010-agent-sessions-are-claude-background-sessions.md)).
- `r3 learn` writes your Review Skill as a plain file, from a run without tools, and only what you accept. Your rules also go into the prompt of the Overview, to whichever provider writes it. That run cannot change files: `claude` can only read and search them, `codex` can also run shell commands in its read-only sandbox, and `agy` and HTTP providers see the prompt alone. r3 never submits a Review by itself, whatever it learned ([ADR 0011](adr/0011-r3-learns-but-never-submits-alone.md)).
- r3 asks once for each head commit before it runs the PR's tests, benchmarks, or linters ([ADR 0007](adr/0007-consent-before-running-pr-code.md)).

## The record of your Reviews

Each time GitHub accepts a Review you submit, r3 adds an entry to a file on your machine. It writes nothing there at any other time, and never sends the file anywhere. An entry holds:

- the time, GitHub's id for the Review, the head commit and your verdict
- the comments sent, with their text, and for those r3 proposed, where each came from and r3's original text
- what r3 put in the Review's summary, but not the summary you sent
- the text and place of each Finding you had, and what became of it: commented, edited, fixed, marked but not sent, skipped, or not looked at

A Finding you never selected or opened is "not looked at", not "skipped". This lets r3 tell your own words from its own ([ADR 0011](adr/0011-r3-learns-but-never-submits-alone.md)).

The [spec](spec.md) has the full design, the user stories, and the known limits. The [ADRs](adr) record every decision, and [research](research) holds the facts behind them.
