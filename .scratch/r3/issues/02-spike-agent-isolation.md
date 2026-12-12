# 02: Spike: verify agent isolation from the PR's own config

**What to build:** Evidence that `claude -p --setting-sources user --strict-mcp-config` with an explicit `--allowedTools` list does **not** run hooks from a worktree's `.claude/settings.json` (or `settings.local.json`) and does **not** start servers from its `.mcp.json` (ADR 0003). Plant a hook and an MCP server that each write a marker file, run each job shape r3 will use (analysis: `Read, Grep, Glob`; Edit: plus `Edit, Write` with `--permission-mode acceptEdits`), and check the marker files are never created. Also record: whether the worktree's `CLAUDE.md` is loaded, startup latency per run, the `structured_output` behaviour with `--json-schema`, and the CLI version tested. Write the findings to `docs/research/`.

**Blocked by:** None (can start immediately)

**Status:** done (docs/research/2026-12-12-agent-isolation-spike.md)

- [ ] A reproducible script (kept in the findings doc) plants the hook and MCP server and runs every job shape.
- [ ] The findings state, per flag combination, whether hooks or MCP fired. If anything fires, ADR 0003 is updated with a working combination before ticket 09 starts.
- [ ] `CLAUDE.md` loading behaviour and the median cold-start latency of `claude -p` are recorded.
- [ ] A one-paragraph recommendation for the Agent module, including how to re-check on CLI upgrades.
