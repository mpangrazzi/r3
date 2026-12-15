<div align="center">

<img src="docs/logo.svg" alt="r3 logo" width="120">

# r3

**Review GitHub pull requests by what they do, not file by file, in your terminal.**

[![CI](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml/badge.svg)](https://github.com/mpangrazzi/r3/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go version](https://img.shields.io/github/go-mod/go-version/mpangrazzi/r3)](go.mod)

</div>

![r3 opening a hayhooks PR: the Goal and Themes, then each Change with its diff and Signals](docs/images/demo.gif)

## Install

```sh
curl -fsSL https://mpangrazzi.github.io/r3/install.sh | bash
```

This installs the [latest release](https://github.com/mpangrazzi/r3/releases/latest) into `~/.local/bin` on macOS or Linux. To install a specific release, set `R3_VERSION` to its tag:

```sh
curl -fsSL https://mpangrazzi.github.io/r3/install.sh | R3_VERSION=v0.2.0 bash
```

For direct downloads, `go install`, and building from source, see [Install r3](docs/install.md).

r3 also needs:

- `git`, and a clone of the repository you review, with its `origin` on github.com.
- [`gh`](https://cli.github.com), logged in with `gh auth login`.
- [`claude`](https://code.claude.com), logged in, for the LLM features. `codex` and `agy` work too (`--provider codex`). Without any of them, run `r3 --no-llm` or pick an [HTTP provider](docs/configuration.md#llm-providers).

## Quick start

Run r3 inside the clone:

```sh
r3          # inbox: PRs waiting on you or your teams, and your own PRs
r3 1234     # open PR #1234
```

r3 groups the PR into a **Goal**, a few **Themes**, and one **Change** per changed function. Press `j` and `k` to move, `x` to mark a Change as reviewed, `n` for the next unreviewed one, and `?` for every key.

## Documentation

- [Install r3](docs/install.md): every install method and the optional tools.
- [Use r3](docs/usage.md): what r3 shows, arguments, flags, and keys.
- [Configure r3](docs/configuration.md): environment variables, LLM providers, and files on disk.
- [How r3 works](docs/how-it-works.md): the design decisions, with links to the [ADRs](docs/adr) and the [spec](docs/spec.md).
- [Develop r3](docs/development.md): build, test, and contribute.
- [Glossary](GLOSSARY.md): the terms r3 uses.

## License

[MIT](LICENSE)
