<div align="center">

<img src="docs/logo.svg" alt="r3 logo" width="120">

# r3

**Review GitHub pull requests by what they do, not file by file, in your terminal.**

[![CI](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml/badge.svg)](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go version](https://img.shields.io/github/go-mod/go-version/mpangrazzi/r3)](go.mod)

</div>

## Install

Install r3 v0.1.0 for your OS and CPU into `~/.local/bin`:

```sh
curl -fsSL https://raw.githubusercontent.com/mpangrazzi/r3/v0.1.0/install.sh | R3_VERSION=v0.1.0 bash
```

The script checks the download against the release checksums. To install somewhere else, set `R3_INSTALL_DIR`. To get the newest release instead, leave out `R3_VERSION`.

You can also download a binary from the [v0.1.0 release](https://github.com/mpangrazzi/r3/releases/tag/v0.1.0) yourself:

| OS | CPU | Binary |
|---|---|---|
| macOS | Apple silicon | [`r3_darwin_arm64.tar.gz`](https://github.com/mpangrazzi/r3/releases/download/v0.1.0/r3_darwin_arm64.tar.gz) |
| macOS | Intel | [`r3_darwin_amd64.tar.gz`](https://github.com/mpangrazzi/r3/releases/download/v0.1.0/r3_darwin_amd64.tar.gz) |
| Linux | x86-64 | [`r3_linux_amd64.tar.gz`](https://github.com/mpangrazzi/r3/releases/download/v0.1.0/r3_linux_amd64.tar.gz) |
| Linux | ARM64 | [`r3_linux_arm64.tar.gz`](https://github.com/mpangrazzi/r3/releases/download/v0.1.0/r3_linux_arm64.tar.gz) |

To install with Go instead, you need Go 1.26 or later and a C compiler, because the tree-sitter parsers are C code. On macOS, `xcode-select --install` gives you one.

```sh
go install github.com/mpangrazzi/r3@v0.1.0
```

To build from source:

```sh
git clone https://github.com/mpangrazzi/r3.git
cd r3
go build -o r3 .
```

## What r3 does

GitHub lists a pull request's files in alphabetical order. In a 300-file PR, the one function that matters sits between a lockfile and some generated mocks. r3 groups the same PR by what it tries to do:

- **Goal**: one sentence that says what the PR is for.
- **Themes**: about six groups of Changes that cut across files, sorted by how much attention they need. Noise always comes last: lockfiles, generated or vendored code, pure renames, and whitespace.
- **Changes**: one per changed function, method, or type, found with tree-sitter. Each Change has a highlighted diff, its review threads, and **Signals**. Signals show complexity, length, nesting, and parameter count before and after, against the limits of the language's standard linter.

r3 builds the Changes from the diff, so they show up at once. An LLM writes the Goal and the Themes a few seconds later, and r3 caches them for each head commit.

From any selection you can:

- Run an **Insight**: Explain, Impact, Risks, Perf, Style, Tests, Bench, or Ask.
- Turn a **Finding** into a Draft Comment.
- Ask an agent for an **Edit**. The agent works in its own worktree. You review its diff, then send it as a GitHub suggestion or as a pushed commit.

Reviewed marks follow the content of each Change. After a force-push, you reread only what changed. You submit the Review from the terminal.

[GLOSSARY.md](GLOSSARY.md) defines each term.

## Requirements

r3 runs on macOS and Linux. It needs:

- `git`, and a local clone of the repository with its `origin` on github.com. r3 runs inside that clone and never changes its working tree or current branch.
- [`gh`](https://cli.github.com), logged in with `gh auth login`. r3 makes every GitHub call through `gh`, so it uses the same account.
- [`claude`](https://code.claude.com), the Claude Code CLI, logged in. It is the default LLM and the only one that can make Edits. You can skip it: use an [HTTP provider](#llm-providers), or run with `--no-llm` to keep the view without the LLM features.

If `git` or `gh` is missing or logged out, r3 stops and prints the command that fixes it.

Some Insights run tools from the PR. r3 asks you once for each head commit before it runs any of the PR's code. These tools are optional:

- Style and Perf: `golangci-lint` for Go, `ruff` for Python, `eslint` for JavaScript and TypeScript.
- Tests: `go test` for Go, `pytest` for Python.
- Bench: `go` and [`benchstat`](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat).

## Usage

Run r3 inside a clone of the repository:

```sh
r3                 # inbox: PRs waiting on you or your teams, and your own PRs
r3 1234            # open PR #1234
r3 https://github.com/owner/repo/pull/1234
r3 a1b2c3d         # review a local commit or a commit range, read-only
```

In the inbox, `tab` switches to local commits.

Flags can go before or after the argument:

| Flag | Meaning |
|---|---|
| `--provider p` | LLM provider: `claude` (default), `anthropic`, `openai`, `deepseek`, `openrouter`, `ollama`, or `openai-compat` |
| `--model m` | Model name, or `provider:model`, for example `sonnet` or `openai:gpt-4o` |
| `--effort e` | Effort for `claude`: `low`, `medium`, `high`, `xhigh`, or `max` |
| `--colors c` | Colors: `textual-dark`, `tokyo-night`, `catppuccin`, `gruvbox`, or `github-light` |
| `--no-llm` | Never run an LLM |

### Keys

r3 uses vim-like keys. Press `?` to list every key, or `:` to search them. The main keys:

| Key | Action |
|---|---|
| `j` `k`, `l` `enter`, `h` `esc` | Move, go in, go out |
| `tab` | Switch between the Map and the Diff |
| `x` | Mark the Change as reviewed |
| `n` `N` | Go to the next or previous unreviewed Change |
| `u` | Show only unreviewed Changes |
| `/` | Search symbols, paths, and diff text |
| `+`, `s`, `z` | Show more context, side-by-side diff, full-width code |
| `c`, `S`, `v` | Draft Comment, suggested change, select lines |
| `r` `R`, `>` | Reply to or resolve a thread, go to the next open thread |
| `P` | Pending Review: edit, delete, or submit with a verdict |
| `space`, `1`-`8`, `w` | Open the Insight drawer, run an Insight, widen its scope |
| `[` `]`, `f`, `C` | Step through Findings, turn one into an Edit or a Draft Comment |
| `e`, `E`, `a`, `X`, `t` | Start an Edit, show the next one, accept, discard, retry |
| `D` | Send accepted Edits as suggestions or as one pushed commit |
| `{` `}` | Previous or next PR in a stack |
| `o`, `O` | Open the line in `$EDITOR`, open the PR on GitHub |
| `G`, `T` | Analysis settings, next colors |
| `q` | Quit, or go back to the inbox |

## Configuration

r3 has no config file. It reads flags, environment variables, and the settings you save with `G`.

| Variable | Meaning |
|---|---|
| `R3_PROVIDER` | Default for `--provider` |
| `R3_MODEL` | Default for `--model` |
| `R3_BASE_URL` | Endpoint for HTTP providers. Required for `openai-compat`. |
| `R3_API_KEY` | API key for any HTTP provider. Wins over the provider's own variable. |
| `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENROUTER_API_KEY` | Keys for those providers. `ollama` needs none. |
| `EDITOR` | Editor that `o` opens |

`G` edits the model, the effort for `claude`, and the prompts that write the Goal and the Themes. Changes apply at once and are saved for every PR. A flag or an environment variable wins over the saved model.

### LLM providers

By default r3 runs every LLM job with `claude -p`, kept apart from the PR's own Claude config. It loads your user settings only, no project MCP servers or hooks, gives Claude read-only tools, and caps turns and cost ([ADR 0003](docs/adr/0003-claude-cli-sole-agent-backend.md)).

An HTTP provider can write the Goal, the Themes, and most Insights instead ([ADR 0008](docs/adr/0008-http-providers-for-analysis-only.md)). It sees only the prompt and can't read the repository. So Impact and the LLM part of Style are turned off, and Edits still need `claude`. r3 sends the PR's code to a third-party API only when you pick that provider.

```sh
OPENAI_API_KEY=... r3 --provider openai 1234
r3 --model ollama:qwen2.5-coder:14b 1234
R3_BASE_URL=http://localhost:8000/v1/chat/completions r3 --provider openai-compat --model my-model 1234
```

### Files on disk

| Directory | Contents |
|---|---|
| Cache: `~/Library/Caches/r3` on macOS, `$XDG_CACHE_HOME/r3` or `~/.cache/r3` on Linux | PR worktrees, Goals and Themes, Insight and Bench results. You can delete it at any time. r3 removes worktrees of merged or closed PRs. |
| State: `~/Library/Application Support/r3` on macOS, `$XDG_CONFIG_HOME/r3` or `~/.config/r3` on Linux | Reviewed marks, unsent Draft Comments and suggestions, consent records, and settings. r3 never deletes it. |

## How it works

- r3 fetches `pull/N/head` into a cached git worktree and reads diffs and files from git. It calls the GitHub API only for PR details, threads, and submitting the Review ([ADR 0001](docs/adr/0001-local-clone-and-worktree.md)).
- r3 shows the view built from the diff first and adds the LLM results as they arrive. The UI never waits for the LLM ([ADR 0002](docs/adr/0002-deterministic-first-llm-overlay.md)).
- A Change is a symbol. r3 finds it by parsing both sides of each file with tree-sitter, for Go, Python, JavaScript, TypeScript, and TSX. For other files it falls back to diff hunks ([ADR 0004](docs/adr/0004-change-is-a-symbol-via-tree-sitter.md)).
- A reviewed mark is stored under a hash of the Change's content. The mark survives a rebase and clears when the content changes ([ADR 0005](docs/adr/0005-reviewed-marks-keyed-by-content-hash.md)).
- Each Edit runs in its own temporary worktree. r3 never force-pushes ([ADR 0006](docs/adr/0006-each-edit-in-its-own-worktree.md)).
- r3 asks once for each head commit before it runs the PR's tests, benchmarks, or linters ([ADR 0007](docs/adr/0007-consent-before-running-pr-code.md)).

[docs/spec.md](docs/spec.md) has the full design, the user stories, and the known limits. [docs/adr](docs/adr) has every decision, and [docs/research](docs/research) has the research behind them.

## Development

```sh
go build -o r3 .
gofmt -l .
go vet ./...
go test ./...
```

The full test suite takes a few minutes. `TestLargePRBudgets` checks first paint, frame time, and memory on a generated 1,000-file PR. It skips itself when `CI` is set, because shared runners are too slow for its time limits.

The tests use two seams:

- **App seam** in `internal/apptest`: the real TUI against a real temporary git repository, with fake `gh` and `claude` programs first on `PATH`. Tests send keys and check the rendered screen and the recorded calls.
- **Analysis seam** in `internal/analysis`: a pure function from the diff and files to the Review model, with table-driven tests. It never runs commands or touches the network or the disk.

## Contributing

Issues and pull requests are welcome. Before you open a PR, check that `gofmt -l .` prints nothing and that `go vet ./...` and `go test ./...` pass. CI runs the same checks on Linux and macOS. Use the terms in [GLOSSARY.md](GLOSSARY.md) in code and UI text. To record a decision that is hard to undo, add an ADR to `docs/adr`.

## License

[MIT](LICENSE)
