# HTTP LLM providers are allowed for analysis, not for Edits

This partly supersedes ADR 0003, which said `claude -p` is the only backend. `--provider` (or `$R3_PROVIDER`) can now send the Overview and Insights to an HTTP API (Anthropic, OpenAI, DeepSeek, OpenRouter, Ollama, or any OpenAI-compatible endpoint). The reason is cost and choice: a Reviewer without the claude CLI, or one who wants a local model, still gets the Goal, the Themes and most Insights.

An HTTP provider gets the prompt and nothing else. It has no Read, Grep or Glob, so it cannot look past the diff. That has three consequences:

- Edits stay with the agent CLIs that read the worktree (claude, and codex since ADR 0009). There is no tool loop to make them, and the isolation flags of ADR 0003 have no HTTP equivalent.
- Insights that need the repository (`NeedsRepo` in the catalog: Impact, which greps for callers, and Style's LLM half, which reads the repo's conventions) are greyed out with the reason, like the degraded mode of story 37 in `docs/spec.md`. Without tools the model would invent callers and conventions.
- The other Insight prompts tell an HTTP model it sees only the diff, so it says so instead of guessing.

The claude path's `--max-budget-usd` and `--max-turns` caps do not exist over HTTP. A single request per job bounds the cost instead. Insight results are cached per provider, so one provider's Findings are never shown as another's. Sending the PR's code to a third-party API is the Reviewer's explicit choice by flag or environment variable. r3 never picks a provider on its own.
