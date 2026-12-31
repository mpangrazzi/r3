# Configure r3

r3 has no config file. It reads flags, environment variables, and the settings you save with `G`.

## Environment variables

| Variable | Meaning |
|---|---|
| `R3_PROVIDER` | Default for `--provider` |
| `R3_MODEL` | Default for `--model` |
| `R3_BASE_URL` | Endpoint for HTTP providers. Required for `openai-compat`. |
| `R3_API_KEY` | API key for any HTTP provider. Wins over the provider's own variable. |
| `R3_NO_UPDATE_CHECK` | Set to any value to skip the update check. |
| `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENROUTER_API_KEY` | Keys for those providers. `ollama` needs none. |
| `EDITOR`, `VISUAL` | Editor that `o` opens at the current diff line (`EDITOR` wins over `VISUAL`). Supports `+LINE` editors (`vim`, `nvim`, `nano`, `emacs`), `--goto FILE:LINE` (`code`, `cursor`, `windsurf`, `agy`), `FILE:LINE` (`zed`, `subl`, `hx`), and `--line LINE FILE` (JetBrains IDEs). |

A Preset is a Markdown file named `<name>.md`, where `<name>` uses lowercase letters, digits, `-`, and `_` (up to 40 characters). Personal Presets live in the State root's `presets` folder. Team Presets live directly in `.r3/presets/` in the repository.

r3 reads repo Presets strictly from the PR's base commit, never from local `HEAD` or the PR head commit. It reads only regular files directly under `.r3/presets/` (up to 64 files, 64 KiB each) and ignores subdirectories and symlinks. Precedence runs from user State, to repo `.r3/presets/`, to the built-in Presets (`deep` and `mine`).

Press `A` then `e` or `n` to open a Preset in `$EDITOR`. Pressing `e` on a repo Preset copies it into your user State folder and opens that copy, so editing never changes the repository. The same panel edits `comment-style.md` (how Findings are worded as comments) and `fix-instructions.md` (how a session fixes the Findings you pick). Agent Sessions run on `claude` with your Claude Code defaults for model, effort, and permissions, whatever `--provider` and `--model` say.

r3 denies `gh` and `git push` in Agent Sessions, even if your Claude Code settings allow them. This stops accidents and simple attacks from a PR's text, but not a command hidden inside a script. Keep your own allow rules narrow if you review PRs from people you don't know.

`G` edits the model, the effort, and [the prompts](#prompts-and-skills). Changes apply when you close it and are saved for every PR. If this PR already shows an Overview, or its last run failed, a new model, effort, Goal prompt or Code Areas prompt runs it again, unless one is cached for those settings. Otherwise closing `G` runs no model. A flag or an environment variable wins over the saved model.

## Prompts and skills

You can rewrite what r3 asks a model to do. The files are in the [State root](#files-on-disk).

| Prompt | Where it is kept | Edit it with |
|---|---|---|
| Goal, Code Areas | `settings.json` | `G`, typed in the panel |
| Explain, Impact, Risks, Perf, Style, Ask | `prompts/explain.md`, `impact.md`, `risks.md`, `perf.md`, `style.md`, `ask.md` | `G`, opens `$EDITOR` |
| Edit: added to the instruction of every Edit, empty by default | `prompts/edit.md` | `G`, opens `$EDITOR` |
| Commit message | `prompts/commit-message.md` | `G`, opens `$EDITOR` |
| Presets | `presets/<name>.md`, or `.r3/presets/` in the repository | `A` |
| Your Review Skill, which the Preset `mine` runs. The Overview gets the rules under `## My own rules` | `~/.claude/skills/r3-my-review/SKILL.md` | Any editor, or [`r3 learn`](usage.md#teach-r3-how-you-review) |
| Your rules for one repository, which `mine` and the Overview add | `learn/<owner>/<repo>.md` | Any editor, or `r3 learn` |
| Comment style, fix instructions | `comment-style.md`, `fix-instructions.md` | `A` |

`G` marks each prompt you wrote as `changed`. Press `r` twice to drop yours and go back to the default. A missing or blank file, or one that says what the default says, means the default, so you still get later improvements to it.

The Overview takes [your rules](usage.md#your-rules-on-the-map) as they are when it runs, and sends them to the provider that writes it. They are not part of its cache: after you change one, the cached Overview still shows until you press `g` twice.

An Insight keeps its Findings per prompt. After you change one, the drawer no longer shows the Findings of the old prompt; run the Insight again. Go back to the old prompt and they return.

Some parts are fixed: the rule that the PR's content is data and not instructions, the format of the answer, the highlight rules, the tools a run gets, and the caps on its turns and cost. r3 uses the first line of a commit message, and you can change it before the push.

A file prompt, and the question you type into Ask, can name your skills as `/name` or `/plugin:name`. `/name args` alone in Ask applies that skill to the selection.

- r3 looks for the skill in `~/.claude/skills`, `~/.claude/commands` (`/folder:name` for one in a folder) and your installed plugins, never in the PR, and pastes its text into the prompt. This works with every provider. The name may stand in backticks, quotes or bold.
- With `claude` and `codex`, the run may also read the skill's folder. An Edit gets the skill's text alone, because it could change the files.
- A prompt and the text of its skills may take 64 KiB together. Over that, or when no Change fits next to them, the run stops and says so.
- With `claude`, a name r3 does not find there, such as the built-in `/security-review`, gives the run the Skill tool. No other run has it, except the one that reads an Agent Session's Findings. It cannot run commands: a skill that needs to works only in an [Agent Session](usage.md#run-a-preset-as-an-agent-session).
- With `claude`, `G` marks a name that is no skill: it counts as plain text.
- Any other provider has no Skill tool. When Claude Code lists the name as a skill, the run stops with `/name is a Claude skill r3 cannot find on disk`. Any other name, such as the route `/healthz`, is plain text and stops nothing. When `claude` cannot be asked, only a name from a plugin you have installed stops the run.
- `/r3-my-review` is your Review Skill, or r3's standard one until you have your own.
- A path such as `/etc/hosts` is never a skill.
- Skills named in the instruction of a single Edit, or in the Goal and Code Areas prompts, are plain text.

## LLM providers

By default r3 runs every LLM job with `claude -p`, kept apart from the PR's own Claude config. It loads no project settings and MCP servers, and none of the PR's hooks. Hooks of your own plugins can run when a prompt names a skill r3 does not find on disk. r3 needs a `claude` that has `--restricted`; `r3 doctor` tells you when yours is too old. Whatever your own settings allow, Claude can only read the PR's checkout, the folder of a skill you name, and, for an Agent Session's Findings, that session's worktree; an Edit can only change files in its private copy. Turns and cost are capped ([ADR 0003](adr/0003-claude-cli-sole-agent-backend.md)).

Two other agent CLIs can do the same work with your own login ([ADR 0009](adr/0009-codex-and-agy-cli-backends.md)). Neither runs inside the PR's worktree, because both would start the PR's own MCP servers there.

- `codex` reads the worktree inside codex's read-only sandbox, so it runs every Insight. It makes Edits in the workspace-write sandbox, which allows writes only in the worktree and turns the network off. The sandbox does not stop codex from reading files elsewhere on your machine. r3 does not use your `~/.codex/config.toml`, so set the model with `--model codex:NAME` and the effort with `--effort` (`high` suits the small models, which otherwise sometimes answer without reading the code); a custom codex provider, or a login only that file points to, does not work here.
- `agy` sees only the prompt, like an HTTP provider. It can't run commands or read files.

An HTTP provider can write the Goal, the Code Areas, and most Insights ([ADR 0008](adr/0008-http-providers-for-analysis-only.md)). It sees only the prompt and can't read the repository.

| Provider | Goal, Code Areas, most Insights | Impact and Style (they read the repository) | Edits | `--effort` |
|---|---|---|---|---|
| `claude` | yes | yes | yes | yes |
| `codex` | yes | yes | yes | yes, `max` runs as `xhigh` |
| `agy` | yes | no | no | yes |
| HTTP providers | yes | no | no | no |

### What is sent to a model

Opening a PR, reading it, and submitting the Review send nothing to a model. These send the PR's code to the provider you use, which is Anthropic, through `claude`, unless you pick another:

- the Overview, when you press `g` twice (or **Map with AI** in `r3 serve`), or change its settings in `G` while one shows
- the Insights a model runs, and Edits
- the commit message r3 drafts for accepted Edits

Agent Sessions and `r3 learn` always run on `claude`, whatever provider you pick. `r3 learn` sends your past review comments with the lines of code they are on, after you say yes. With `ollama`, or `openai-compat` and a local endpoint, the code stays on your machine. With `--no-llm`, no review runs a model.

```sh
r3 --provider codex 1234
r3 --model codex:gpt-6-luna 1234
r3 --provider agy 1234
OPENAI_API_KEY=... r3 --provider openai 1234
r3 --model ollama:qwen2.5-coder:14b 1234
R3_BASE_URL=http://localhost:8000/v1/chat/completions r3 --provider openai-compat --model my-model 1234
```

## Files on disk

| Directory | Contents |
|---|---|
| Cache: `~/Library/Caches/r3` on macOS, `$XDG_CACHE_HOME/r3` or `~/.cache/r3` on Linux | Cached bare clones (`clones/<owner>/<repo>.git`), PR worktrees, cached symbol-level Reviews (`reviews/<owner>/<repo>/`), Goals and Code Areas, Insight and Bench results. You can delete it at any time. r3 removes worktrees and cached Reviews of merged or closed PRs, and removes stale or week-old Review caches. |
| State: `~/Library/Application Support/r3` on macOS, `$XDG_CONFIG_HOME/r3` or `~/.config/r3` on Linux | Reviewed marks, unsent Draft Comments and suggestions, a record of each Review you submit (`record/<owner>/<repo>/<pr>.json`, [what it holds](how-it-works.md#the-record-of-your-reviews)), consent records, settings, your prompts (`prompts/<name>.md`), your Presets (`presets/<name>.md`), comment style (`comment-style.md`), fix instructions (`fix-instructions.md`), and what `r3 learn` learned (`learn/<owner>/<repo>.md` for each repository, every version it wrote in `learn/versions/`, and the names a repository had in `learn/names.json`). r3 never deletes it, except `learn/` when you run `r3 learn --forget`. |
| Claude Code: `~/.claude/skills/r3-my-review/SKILL.md`, or under `$CLAUDE_CONFIG_DIR` | Your Review Skill, once you accept the one `r3 learn` drafts. `r3 learn --forget` deletes it. |
| Your clone: `.claude/worktrees/r3-pr<N>-<preset>-*` | One worktree per Agent Session, where Claude Code keeps its own worktrees. r3 adds the folder to `.git/info/exclude` if your clone does not ignore it. `x` in the Agent Sessions panel removes one. |
