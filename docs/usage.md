# Use r3

This page covers what r3 shows you, how to open a review, and the keyboard and mouse controls.

## What r3 shows

GitHub lists a pull request's files in alphabetical order. In a 300-file PR, the one function that matters sits between a lockfile and some generated mocks. r3 groups the same PR by what it tries to do:

- **Goal**: a short explanation of what the PR is for.
- **Code Areas**: about six groups of Changes that cut across files, sorted by how much attention they need. Noise always comes last: lockfiles, generated or vendored code, pure renames, and whitespace.
- **Changes**: one per changed function, method, or type, found with tree-sitter. Each Change has a highlighted diff, its review threads, and **Signals**. Signals show complexity, length, nesting, and parameter count before and after, against the limits of the language's standard linter.

You can start reading the diff while the model works. Initially, r3 shows the PR title and description and groups Changes by directory or file type. With `--no-llm`, you keep this view. Otherwise, the model writes the Goal and groups Changes by purpose. r3 caches the result for that commit range, model, effort, and prompt.

From any selection you can:

- Run an **Insight**: Explain, Impact, Risks, Perf, Style, Tests, Bench, or Ask.
- Turn a **Finding** into a Draft Comment.
- Ask an agent for an **Edit**. The agent works in its own worktree. You review its diff, then send it as a GitHub suggestion or as a pushed commit.

Reviewed marks follow the content of each Change. After a force-push, you reread only what changed. You submit the Review from the terminal.

[GLOSSARY.md](../GLOSSARY.md) defines each term.

The [demo](images/haystack-review.gif) and screenshots pair the real diff from [Haystack PR #14160](https://github.com/deepset-ai/haystack/pull/14160) with a sample Goal, Code Areas, and Insight. The PR adds an optional progress bar.

![The PR Map groups 36 Changes into six Code Areas. The selected Async API area asks whether False overrides the environment setting.](images/pr-map.png)

Open **Async API** with `enter`, then press `j` to see how `Pipeline.run_async` takes the new argument.

![The Code Areas tree next to the highlighted run_async diff. The argument count rises from three to four.](images/review.png)

Press `x` to mark that Change as reviewed and `n` to move to `Pipeline.stream`. Press `1` to run Explain, then `C` to turn the Finding into a Draft Comment. Edit it and press `enter` to save it locally. Press `P` to review your drafts before submitting.

![The Explain Finding and a draft asking for a test beside the new progress_bar argument in Pipeline.stream](images/insights.png)

## Open a review

Run r3 inside a clone of the repository:

```sh
r3                 # inbox: PRs waiting on you or your teams, and your own PRs
r3 1234            # open PR #1234
r3 https://github.com/owner/repo/pull/1234
r3 a1b2c3d         # review a local commit or a commit range, read-only
```

In the inbox, `tab` switches to local commits. Bot PRs carry a `[bot]` tag. The `+N -M` size goes from dim through amber to bold red as the PR grows, so big PRs stand out.

![The deepset-ai/haystack inbox filtered by “bar” with PR #14160 selected](images/inbox.png)

Flags can go before or after the argument:

| Flag | Meaning |
|---|---|
| `--provider p` | LLM provider: `claude` (default), `codex`, `agy`, `anthropic`, `openai`, `deepseek`, `openrouter`, `ollama`, or `openai-compat` |
| `--model m` | Model name, or `provider:model`, for example `sonnet` or `openai:gpt-4o` |
| `--effort e` | Effort for `claude`, `codex`, or `agy`: `low`, `medium`, `high`, `xhigh`, or `max` |
| `--colors c` | Colors: `textual-dark`, `tokyo-night`, `catppuccin`, `gruvbox`, or `github-light` |
| `--no-llm` | Never run an LLM |

## Keys

r3 uses vim-like keys. Press `?` to list every key, or `:` to search them. The main keys:

| Key | Action |
|---|---|
| `j` `k`, `l` `enter`, `h` `esc` | Move, go in, go out |
| `tab` | Switch between the Map and the Diff |
| `PgUp` `PgDn` | Read a long Finding or settings prompt. On the Map, scroll to connections without changing the selection. Use `j` or `k` to select another Code Area. |
| `x` | Mark the Change as reviewed |
| `n` `N` | Go to the next or previous unreviewed Change |
| `u` | Show only unreviewed Changes |
| `/` | Search symbols, paths, and diff text |
| `+`, `s`, `z` | Show more context, side-by-side diff, full-width code |
| `c`, `S`, `v` | Draft Comment, suggested change, select lines |
| `r` `R`, `>` | Reply to or resolve a thread, go to the next open thread |
| `P` | Pending Review: edit, delete, open in `$EDITOR` (`o`), or submit with a verdict |
| `space`, `1`-`8`, `w` | Open the Insight drawer, run an Insight, widen its scope |
| `[` `]`, `f`, `C` | Step through Findings, turn one into an Edit or a Draft Comment |
| `e`, `E`, `a`, `X`, `t` | Start an Edit, show the next one, accept, discard, retry |
| `D` | Send accepted Edits as suggestions or as one pushed commit |
| `{` `}` | Previous or next PR in a stack |
| `o`, `O` | Open the current diff file and line in `$EDITOR` (or `$VISUAL`), open the PR on GitHub |
| `G`, `T` | Analysis settings, next colors |
| `q` | Quit, or go back to the inbox |

## Mouse

You can use the mouse alongside the keyboard:

- Click a tab, a Code Area on the Map, or a row in the Code Areas tree to open or select it.
- Scroll the wheel to move the active pane.
- Drag the border between the Code Areas tree and the Diff pane to resize them horizontally.
- Drag the top border of the Insight drawer to resize it vertically.
- Drag inside any panel to select text inside that panel only. Releasing the mouse copies the plain text to your clipboard through OSC 52 and the local clipboard tool (`pbcopy`, `wl-copy`, `xclip`, or `xsel`).
