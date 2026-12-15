# Configure r3

r3 has no config file. It reads flags, environment variables, and the settings you save with `G`.

## Environment variables

| Variable | Meaning |
|---|---|
| `R3_PROVIDER` | Default for `--provider` |
| `R3_MODEL` | Default for `--model` |
| `R3_BASE_URL` | Endpoint for HTTP providers. Required for `openai-compat`. |
| `R3_API_KEY` | API key for any HTTP provider. Wins over the provider's own variable. |
| `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENROUTER_API_KEY` | Keys for those providers. `ollama` needs none. |
| `EDITOR` | Editor that `o` opens |

`G` edits the model, the effort for `claude`, and the prompts that write the Goal and the Themes. Changes apply at once and are saved for every PR. A flag or an environment variable wins over the saved model.

## LLM providers

By default r3 runs every LLM job with `claude -p`, kept apart from the PR's own Claude config. It loads your user settings only, no project MCP servers or hooks, gives Claude read-only tools, and caps turns and cost ([ADR 0003](adr/0003-claude-cli-sole-agent-backend.md)).

An HTTP provider can write the Goal, the Themes, and most Insights instead ([ADR 0008](adr/0008-http-providers-for-analysis-only.md)). It sees only the prompt and can't read the repository. So Impact and the LLM part of Style are turned off, and Edits still need `claude`. r3 sends the PR's code to a third-party API only when you pick that provider.

```sh
OPENAI_API_KEY=... r3 --provider openai 1234
r3 --model ollama:qwen2.5-coder:14b 1234
R3_BASE_URL=http://localhost:8000/v1/chat/completions r3 --provider openai-compat --model my-model 1234
```

## Files on disk

| Directory | Contents |
|---|---|
| Cache: `~/Library/Caches/r3` on macOS, `$XDG_CACHE_HOME/r3` or `~/.cache/r3` on Linux | PR worktrees, Goals and Themes, Insight and Bench results. You can delete it at any time. r3 removes worktrees of merged or closed PRs. |
| State: `~/Library/Application Support/r3` on macOS, `$XDG_CONFIG_HOME/r3` or `~/.config/r3` on Linux | Reviewed marks, unsent Draft Comments and suggestions, consent records, and settings. r3 never deletes it. |
