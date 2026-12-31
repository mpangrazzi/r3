<div align="center">

<img src="docs/logo.svg" alt="r3 logo" width="120">

# r3

**Review GitHub pull requests by what they do, not file by file, in your terminal.**

[![CI](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml/badge.svg)](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go version](https://img.shields.io/github/go-mod/go-version/mpangrazzi/r3)](go.mod)

</div>

![Reviewing Haystack PR #14160 in r3, from the inbox and PR Map through a Change, its Signals, and an Insight turned into a Draft Comment](docs/images/haystack-review.gif)

The [walkthrough](docs/usage.md) uses a real Haystack diff with a sample Goal, Code Areas, and Insight. Your model may group the Changes differently.

GitHub shows a pull request as files in alphabetical order. In a 300-file PR, the one function that matters sits between a lockfile and some generated mocks. r3 shows the same PR by what it does:

- **Goal**: a short explanation of what the PR is for. You read it first, so you know what to check the code against.
- **Code Areas**: about six groups of Changes that serve one purpose, across files. They're ranked by how much attention they need, and each says what to verify. Noise (lockfiles, generated code, renames) always comes last.
- **Changes**: one per changed function, method, or type, with a highlighted diff and before/after complexity Signals. r3 parses Go, Python, JavaScript, TypeScript, and TSX; in other languages, a Change is a diff hunk.

Press `g` twice and an LLM writes the Overview, in three levels: the Goal, the Code Areas, and the role of each Change. Opening a PR runs no model, so an easy PR costs nothing. With `--no-llm`, r3 uses the PR title and description and groups Changes by directory or file type. Diffs, Signals, and Reviewed marks still work.

Opening a PR sends nothing to a model. The Overview, the Insights a model runs, and Edits send code to your model's provider: Anthropic, through `claude`, unless you [pick another](docs/configuration.md#what-is-sent-to-a-model). Agent Sessions always run on `claude`.

Work through the Code Areas top down, mark each Change as reviewed, and stop when what's left is Noise. For an easy PR, press `Y` twice to approve it, or `M` twice to approve and merge it. Reviewed marks follow the code, so after a force-push you reread only what changed.

From any Change or Code Area you can also ask an LLM to explain it or look for risks, turn what it finds into review comments, or have an agent make an edit you send back as a suggestion. You submit the review without leaving the terminal.

`r3 learn` reads your past review comments and drafts your own Review Skill from them, a plain file you approve, edit and [run on a PR](docs/usage.md#teach-r3-how-you-review). Here is [an example](examples/review-skill/SKILL.md).

Save how you like to review as a personal Preset, or share team Presets checked into `.r3/presets/`. Start a Preset on several PRs at once as Claude Code background Agent Sessions. When one finishes, r3 turns what it found into Draft Comments for you to read and submit.

## Install

On macOS or Linux with Homebrew:

```sh
brew install mpangrazzi/tap/r3
```

Or install the [latest release](https://github.com/mpangrazzi/r3/releases/latest) into `~/.local/bin`:

```sh
curl -fsSL https://mpangrazzi.github.io/r3/install.sh | bash
```

To install a specific release with the script, set `R3_VERSION` to its tag from the [releases page](https://github.com/mpangrazzi/r3/releases). Versions before v0.15.1 have a known security problem:

```sh
curl -fsSL https://mpangrazzi.github.io/r3/install.sh | R3_VERSION=vX.Y.Z bash
```

For direct downloads, `go install`, and building from source, see [Install r3](docs/install.md).

r3 also needs:

- `git`. Pass a PR URL or `owner/repo#N` to review from any directory, or run inside a clone with its `origin` on github.com.
- [`gh`](https://cli.github.com), logged in with `gh auth login`.
- [`claude`](https://code.claude.com), logged in, for the LLM features. `codex` and `agy` work too (`--provider codex`). Without any of them, run `r3 --no-llm` or pick an [HTTP provider](docs/configuration.md#llm-providers).

Run `r3 doctor` from any directory to check your setup.

## Quick start

Run r3 inside a clone, or from any directory for your PRs and the ones waiting on you in every repository, a PR URL, or `owner/repo#N`:

```sh
r3                                        # inbox: PRs waiting on you or your teams, and your own PRs
r3 1234                                   # open PR #1234 in the current clone
r3 https://github.com/owner/repo/pull/123 # open any PR without a local clone
r3 owner/repo#123                         # shorthand for the same PR
r3 serve                                  # local web UI in your browser (shares Reviewed marks and Draft Comments)
r3 learn                                  # draft your Review Skill from your past review comments
r3 doctor                                 # check git, gh, storage, LLM, and optional insight tools
```

In the inbox, type to filter PRs, use the arrow keys to select one, and press `enter` to open it. On the Map, use `j` and `k` to select a Code Area. Press `enter` to open it, then `j` to select a Change. Press `x` to mark it as reviewed and `n` to jump to the next unreviewed Change. Press `?` for help.

## Documentation

- [Install r3](docs/install.md): every install method and the optional tools.
- [Use r3](docs/usage.md): what r3 shows, arguments, flags, keys, and mouse.
- [Configure r3](docs/configuration.md): environment variables, LLM providers, and files on disk.
- [How r3 works](docs/how-it-works.md): the design decisions, with links to the [ADRs](docs/adr) and the [spec](docs/spec.md).
- [Develop r3](docs/development.md): build, test, and contribute.
- [Glossary](GLOSSARY.md): the terms r3 uses.

## License

[MIT](LICENSE)
