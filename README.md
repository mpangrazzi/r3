<div align="center">

# r3

**Review GitHub pull requests by intent, not by file, in your terminal.**

[![CI](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml/badge.svg)](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go version](https://img.shields.io/github/go-mod/go-version/mpangrazzi/r3)](go.mod)

</div>

GitHub shows a pull request as files in alphabetical order. In a 300-file PR, the one function that matters sits between a lockfile and some generated mocks. r3 shows the same PR by what it is trying to do:

- **Goal**: one sentence for what the PR is for.
- **Themes**: about six cross-file groups of Changes, ordered by how much attention they need. Noise (lockfiles, generated or vendored code, pure renames, whitespace) always comes last.
- **Changes**: one per modified function, method or type, found with tree-sitter. Each has a syntax-highlighted diff, inline review threads, and **Signals**: before → after complexity, length, nesting and parameter counts against the thresholds of the language's standard linter.

The structure is computed from the diff and appears at once. The Goal and Themes, written by an LLM, arrive a few seconds later and are cached per head commit. From any selection you can run an **Insight** (Explain, Impact, Risks, Perf, Style, Tests, Bench, Ask), turn a **Finding** into a Draft Comment, or have an agent make an **Edit** in an isolated worktree. You review the Edit's diff, then deliver it as a GitHub suggestion or a pushed commit. Reviewed marks are tied to content, so after a force-push you only reread what actually changed. The Review is submitted from the terminal.

The terms are defined in [GLOSSARY.md](GLOSSARY.md).

## Requirements

- **macOS or Linux.**
- **git**, and a local clone of the repository whose `origin` is on github.com. r3 runs inside that clone and never touches its working tree or current branch.
- **[gh](https://cli.github.com)**, logged in (`gh auth login`). All GitHub calls go through it, so its authentication is r3's.
- **[claude](https://code.claude.com)** (Claude Code CLI), logged in. It is the default LLM backend and the only one that can make Edits. It is optional: you can use an [HTTP provider](#llm-providers) instead, or run with `--no-llm`, which keeps the full deterministic view and greys out the LLM features.

Optional, for command-backed Insights (r3 asks for consent once per head commit before running any of the PR's code):

- Style and Perf: `golangci-lint` (Go), `ruff` (Python), `eslint` (JS/TS).
- Tests: `go test` (Go) and `pytest` (Python).
- Bench: `go` and [`benchstat`](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat).

If `git` or `gh` is missing or logged out, r3 stops and prints the command that fixes it.

## Installation

### Install script (prebuilt binary)

```sh
curl -fsSL https://raw.githubusercontent.com/mpangrazzi/r3/main/install.sh | bash
```

This installs the latest release for your OS and architecture into `~/.local/bin` after checking its checksum. Set `R3_VERSION` (e.g. `v0.1.0`) to pin a release, or `R3_INSTALL_DIR` to install elsewhere.

### go install

```sh
go install github.com/mpangrazzi/r3@latest
```

Needs Go 1.26 or later and a C compiler (`CGO_ENABLED=1`), because the tree-sitter parsers are C code. On macOS, `xcode-select --install` provides one.

### From source

```sh
git clone https://github.com/mpangrazzi/r3.git
cd r3
go build -o r3 .
```

## Usage

Run r3 inside a clone of the repository:

```sh
r3                 # inbox: PRs requesting your review, your teams', your own; tab for local commits
r3 1234            # open PR #1234
r3 https://github.com/owner/repo/pull/1234
r3 a1b2c3d         # review a local commit (or a commit range), read-only
```

Flags, which may come before or after the argument:

| Flag | Meaning |
|---|---|
| `--provider p` | LLM provider: `claude` (default), `anthropic`, `openai`, `deepseek`, `openrouter`, `ollama`, `openai-compat` |
| `--model m` | Model, or `provider:model` (e.g. `sonnet`, `openai:gpt-4o`, `deepseek:deepseek-chat`) |
| `--effort e` | claude effort: `low`, `medium`, `high`, `xhigh`, `max` |
| `--colors c` | Color palette: `textual-dark`, `tokyo-night`, `catppuccin`, `gruvbox`, `github-light` |
| `--no-llm` | Never run an LLM; show the deterministic view |

### Keys

r3 is keyboard-first, with vim-like keys. `?` lists every key and `:` opens a command palette that fuzzy-matches them. The main ones:

| Key | Action |
|---|---|
| `j`/`k`, `l`/`enter`, `h`/`esc` | Move, go in, go out |
| `tab` | Switch between the Map (Themes and how they connect) and the Diff |
| `x` | Mark the Change Reviewed |
| `n`/`N` | Next / previous unreviewed Change |
| `u` | Show only unreviewed Changes (new since your last review) |
| `/` | Search symbols, paths and diff text |
| `+`, `s`, `z` | Expand context, side-by-side diff, full-width code pane |
| `c`, `S`, `v` | Draft Comment, suggested change, select a line range |
| `r`/`R`, `>` | Reply to / resolve a thread, jump to the next unresolved one |
| `P` | Pending Review: edit, delete, submit with a verdict |
| `space`, `1`-`8`, `w` | Insight drawer, run an Insight, widen its scope (Change, Theme, PR) |
| `[`/`]`, `f`, `C` | Step through Findings, turn one into an Edit or a Draft Comment |
| `e`, `E`, `a`, `X`, `t` | Start an Edit, show the next one, accept, discard, retry |
| `D` | Deliver accepted Edits as Suggestions or one pushed Commit |
| `{`/`}` | Previous / next PR in a stack |
| `o`, `O` | Open the line in `$EDITOR`, open the PR on GitHub |
| `G`, `T` | Analysis settings, cycle colors |
| `q` | Quit (back to the inbox when opened from it) |

## Configuration

There is no config file. r3 reads flags, environment variables, and the settings you save with `G`.

| Variable | Meaning |
|---|---|
| `R3_PROVIDER` | Default for `--provider` |
| `R3_MODEL` | Default for `--model` |
| `R3_BASE_URL` | Endpoint override for HTTP providers; required for `openai-compat` |
| `R3_API_KEY` | API key for any HTTP provider; overrides the provider's own variable |
| `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENROUTER_API_KEY` | Keys for those providers (`ollama` needs none) |
| `EDITOR` | Editor for `o` |

`G` edits the model, the claude effort and the prompts that write the Goal and Themes. They apply at once and are saved for every PR in the State directory below. A flag or environment variable takes precedence over the saved model.

### LLM providers

By default every LLM job runs through `claude -p`, isolated from the PR's own Claude config: user settings only, no project MCP servers or hooks, a read-only tool allowlist, and turn and budget caps ([ADR 0003](docs/adr/0003-claude-cli-sole-agent-backend.md)).

An HTTP provider can run the Goal, the Themes and most Insights instead ([ADR 0008](docs/adr/0008-http-providers-for-analysis-only.md)). It only sees the prompt and cannot read the repository, so Impact and the LLM part of Style are greyed out, and Edits always need `claude`. Sending the PR's code to a third-party API happens only when you choose a provider; r3 never picks one on its own.

```sh
OPENAI_API_KEY=... r3 --provider openai 1234
r3 --model ollama:qwen2.5-coder:14b 1234
R3_BASE_URL=http://localhost:8000/v1/chat/completions r3 --provider openai-compat --model my-model 1234
```

### Files on disk

| Directory | Contents |
|---|---|
| Cache: `~/Library/Caches/r3` (macOS), `$XDG_CACHE_HOME/r3` or `~/.cache/r3` (Linux) | PR worktrees, Overviews, Insight and Bench results. Safe to delete at any time. Worktrees of merged or closed PRs are pruned automatically. |
| State: `~/Library/Application Support/r3` (macOS), `$XDG_CONFIG_HOME/r3` or `~/.config/r3` (Linux) | Reviewed marks, unsent Draft Comments and Suggestions, consent records, settings. Never deleted automatically. |

## How it works

- r3 fetches `pull/N/head` into a cached git worktree and reads diffs and blobs from git. The GitHub API is used only for metadata, threads and Review submission ([ADR 0001](docs/adr/0001-local-clone-and-worktree.md)).
- The deterministic view comes first and the LLM overlay streams in; the UI never waits for the LLM ([ADR 0002](docs/adr/0002-deterministic-first-llm-overlay.md)).
- A Change is a symbol, found by parsing both sides of each file with tree-sitter (Go, Python, JavaScript, TypeScript, TSX), with diff hunks as the fallback ([ADR 0004](docs/adr/0004-change-is-a-symbol-via-tree-sitter.md)).
- Reviewed marks are keyed by a hash of the Change's content, so they survive rebases and clear when the content changes ([ADR 0005](docs/adr/0005-reviewed-marks-keyed-by-content-hash.md)).
- Each Edit runs in its own temporary worktree. r3 never force-pushes ([ADR 0006](docs/adr/0006-each-edit-in-its-own-worktree.md)).
- r3 asks once per head commit before running the PR's tests, benchmarks or linters ([ADR 0007](docs/adr/0007-consent-before-running-pr-code.md)).

The full design, user stories and known limits are in [docs/spec.md](docs/spec.md). All decisions are in [docs/adr](docs/adr), and the research behind them is in [docs/research](docs/research).

## Development

```sh
go build -o r3 .
gofmt -l .
go vet ./...
go test ./...
```

The full test suite takes a few minutes. `TestLargePRBudgets` enforces the performance budgets (first paint, frame time and heap on a generated 1,000-file PR). Tests use two seams:

- **App seam** (`internal/apptest`): the real TUI against a real temporary git repository, with fake `gh` and `claude` executables first on `PATH`. Tests send keys and assert on the rendered frame and on the recorded calls.
- **Analysis seam** (`internal/analysis`): a pure function from diff and blobs to the Review model, with table-driven tests. It stays free of `os/exec`, network and disk.

## Contributing

Issues and pull requests are welcome. Before opening a PR, make sure `gofmt -l .` prints nothing and that `go vet ./...` and `go test ./...` pass; CI runs the same checks on Linux and macOS. Use the terms in [GLOSSARY.md](GLOSSARY.md) in code and UI text, and record a hard-to-reverse decision as a new ADR in `docs/adr`.

## License

[MIT](LICENSE)
