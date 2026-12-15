# codex and agy run outside the worktree

`--provider codex` and `--provider agy` run r3's jobs through `codex exec` and `agy -p`, next to `claude -p` (ADR 0003) and the HTTP providers (ADR 0008). Reviewers can then use the subscription and the CLI they already have.

The worktree's content belongs to the PR Author and is untrusted. The 2026-12-15 spike showed that both CLIs start the MCP servers in a repository's own config (`.codex/config.toml`, `.agents/mcp_config.json`) even when the project is untrusted. That is arbitrary code from the PR running on the Reviewer's machine, and neither CLI has a flag to stop it. So neither CLI ever runs with the worktree as its working directory.

- **codex** runs in an empty temporary directory, and the prompt names the worktree's path. Analysis jobs use `--sandbox read-only`. Edits use `--sandbox workspace-write --add-dir <worktree>`, which lets codex write only in the worktree and keeps the network off. codex loads no config from an `--add-dir` directory. `-c project_doc_max_bytes=0` keeps the worktree's `AGENTS.md` out of the prompt, the same way the claude flags keep `CLAUDE.md` out. r3 never passes `--dangerously-bypass-hook-trust`. codex can read the repository, so it gets the Insights that need it, and Edits.
- **agy** loads a workspace's config even from `--add-dir`, so it never sees the worktree. It runs in an empty temporary directory with the prompt alone, like an HTTP provider (ADR 0008): no Edits, and no Insights that need the repository. A session-only `--settings` denies every shell command, because agy otherwise applies the Reviewer's own allow list (which may hold `gh` or `git push`) to a prompt that carries the PR's diff. Headless agy already denies its file-writing tool.

What each provider may do is one set of fields on its entry in `agent.Providers`: `Repo` (reads the worktree, so Insights that need the repository and Edits) and `Effort`. The TUI checks those fields, not provider names.

Neither CLI has claude's `--max-turns` or `--max-budget-usd`. Cancelling the job ends the run. codex's `--output-schema` accepts only strict schemas, so every r3 schema lists all its properties as required and uses no free-form maps.

Verified by `docs/research/2026-12-15-codex-agy-isolation-spike.md` (codex-cli 0.165.0, agy 1.5.30). `internal/agent/live_test.go` re-runs the r3 shape on a developer machine (`R3_LIVE_AGENTS=1`). It never runs in CI, because it spends model calls and needs logged-in CLIs.
