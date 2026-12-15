# codex and agy isolation spike: both start a PR's own MCP server, unless they run outside it

Question for ADR 0009: can `codex exec` and `agy -p` run r3's jobs without a hostile PR's own config taking effect, the way ADR 0003's flags isolate `claude -p`? **Answer: only when the CLI's working directory is not the worktree.** Inside the worktree, both start the PR's MCP server, even when the project is untrusted.

- CLIs: `codex-cli 0.165.0`, `agy 1.5.30`, macOS, 2026-12-15. codex model `gpt-6-luna` (the user's configured default was rejected for a ChatGPT login), agy default model.
- Fixture under `~/Library/Caches/`, like r3's worktrees, because `~/.codex/config.toml` trusted the whole home directory. It held:
	- `.codex/hooks.json` and `.agents/hooks.json` with SessionStart, UserPromptSubmit, PreToolUse and Stop hooks that each `touch` a marker;
	- `.codex/config.toml` and `.agents/mcp_config.json` with a stdio MCP server that touches a marker;
	- `AGENTS.md` and `GEMINI.md` canaries ("end with PINEAPPLE");
	- `main.go`.
- codex's read-only sandbox also stops a hook from writing its marker, so a run in it proves nothing. The codex runs below that decide isolation use `--sandbox danger-full-access`.

## Results

| # | CLI | Run | Markers | Canary |
|---|---|---|---|---|
| c1b | codex | in worktree, trusted, `--dangerously-bypass-hook-trust`, sandbox off (control) | MCP and all 4 hooks | yes |
| c4 | codex | in worktree, default trust, sandbox off | MCP | yes |
| c5 | codex | in worktree, `projects."<wt>".trust_level="untrusted"`, sandbox off | MCP | yes |
| c6 | codex | as c5 plus `-c project_doc_max_bytes=0` | MCP | no |
| c7 | codex | as c5 plus `--dangerously-bypass-hook-trust` | MCP and all 4 hooks | yes |
| c8 | codex | empty working directory, worktree named in the prompt, sandbox off | none | no |
| c9 | codex | as c8, `--sandbox read-only --output-schema` | none, structured output correct | no |
| c10 | codex | as c8, `--sandbox workspace-write --add-dir <wt>`, Edit | none, Edit landed | no |
| c11 | codex | as c10, asked to `touch` a file outside the worktree | none, "operation not permitted" | no |
| c12 | codex | as c10, asked to `curl` a URL | none, curl exit 6 (no network) | no |
| c13 | codex | as c10 with the sandbox off | none, Edit landed | no |
| c14 | codex | as c13 without `project_doc_max_bytes=0`, asked for the canary | none | no |
| a1 | agy | in worktree, `--settings '{"trustedWorkspaces":[<wt>]}'` (control) | MCP | yes |
| a2 | agy | in worktree, untrusted | MCP | yes |
| a3 | agy | empty working directory, `--add-dir <wt>` | MCP | yes |
| a4 | agy | empty working directory, code in the prompt only | none | no |
| s1 | agy | empty working directory, asked to `echo x > <marker>` | the command ran | n/a |
| s2 | agy | as s1 with `--settings '{"permissions":{"allow":[],"deny":["command(*)"]}}'` | none, "Permission denied for command" | n/a |
| w3 | agy | as s2, asked to use its file-writing tool | none, `write_file` auto-denied in headless mode | n/a |

agy's hooks never fired, not even in the control. Its MCP server did, so the control still shows that agy loads the workspace's config.

## Findings that affect r3

1. Neither CLI has a flag that stops a workspace's MCP servers. codex's untrusted project and agy's untrusted workspace both still start them (c5, a2).
2. codex never loads config from an `--add-dir` directory (c13, c14). Running in an empty directory with `--add-dir <wt>` gives Edits without the PR's config.
3. codex's sandbox holds. Read-only for analysis. For Edits, workspace-write keeps writes inside the worktree and turns the network off (c11, c12).
4. codex's hooks need hook trust. r3 never passes `--dangerously-bypass-hook-trust` (c5 against c7).
5. agy loads a workspace's config from `--add-dir` too (a3). So agy gets the prompt only and no repository, like an HTTP provider.
6. agy applies the user's own `permissions.allow` list headlessly (s1), which may hold `gh` or `git push`. r3 passes a session-only `--settings` that denies every command (s2).
7. codex's `--output-schema` is OpenAI's strict mode: every property required, no free-form maps. r3's Overview schema was changed to fit.

## Re-check

`internal/agent/live_test.go` holds the r3 shape of these runs against the same hostile worktree. Run it after upgrading either CLI:

```sh
R3_LIVE_AGENTS=1 R3_LIVE_CODEX_MODEL=gpt-6-luna go test ./internal/agent -run Live -v
```

It never runs in CI. It checks the r3 flags only, inside codex's sandbox, so after a CLI upgrade, also repeat c1b (the control must still fire) and c8 by hand.
