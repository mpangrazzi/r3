# Install r3

r3 runs on macOS and Linux.

## Install a release

Install the latest release for your OS and CPU into `~/.local/bin`:

```sh
curl -fsSL https://mpangrazzi.github.io/r3/install.sh | bash
```

The script checks the download against the release checksums. It reads two variables:

- `R3_VERSION` installs a specific release. Use a tag from the [releases page](https://github.com/mpangrazzi/r3/releases), as in `R3_VERSION=vX.Y.Z`. Versions before v0.15.1 have a known security problem.
- `R3_INSTALL_DIR` installs somewhere other than `~/.local/bin`.

```sh
curl -fsSL https://mpangrazzi.github.io/r3/install.sh | R3_VERSION=vX.Y.Z R3_INSTALL_DIR="$HOME/bin" bash
```

You can also download a binary from the [latest release](https://github.com/mpangrazzi/r3/releases/latest) yourself. For a specific release, replace `latest/download` in the link with `download/<tag>`, for example `download/vX.Y.Z`.

| OS | CPU | Binary |
|---|---|---|
| macOS | Apple silicon | [`r3_darwin_arm64.tar.gz`](https://github.com/mpangrazzi/r3/releases/latest/download/r3_darwin_arm64.tar.gz) |
| macOS | Intel | [`r3_darwin_amd64.tar.gz`](https://github.com/mpangrazzi/r3/releases/latest/download/r3_darwin_amd64.tar.gz) |
| Linux | x86-64 | [`r3_linux_amd64.tar.gz`](https://github.com/mpangrazzi/r3/releases/latest/download/r3_linux_amd64.tar.gz) |
| Linux | ARM64 | [`r3_linux_arm64.tar.gz`](https://github.com/mpangrazzi/r3/releases/latest/download/r3_linux_arm64.tar.gz) |

To install with Go instead, you need Go 1.26 or later and a C compiler, because the tree-sitter parsers are C code. On macOS, `xcode-select --install` gives you one.

```sh
go install github.com/mpangrazzi/r3@latest
```

To install a specific release with Go, replace `@latest` with its tag, for example `@vX.Y.Z`.

To build from source:

```sh
git clone https://github.com/mpangrazzi/r3.git
cd r3
go build -o r3 .
```

## Install with Homebrew

Install `r3` (and `gh`) on macOS or Linux from the tap:

```sh
brew install mpangrazzi/tap/r3
```

If Homebrew prompts you to trust the tap first, run `brew trust mpangrazzi/tap` and re-run the install command. Every release also publishes `r3.rb` alongside the tarballs and checksums, and `.github/workflows/release.yml` updates `mpangrazzi/homebrew-tap` when `HOMEBREW_TAP_TOKEN` is configured.

## Update r3

If you installed with Homebrew, run `brew update && brew upgrade r3`. Otherwise run the install command again. If `r3 --version` still shows the old version, `which -a r3` lists the copies on your `PATH`: the first one runs. When a newer release is out, r3 says so in its header at launch and again when you quit. The check asks GitHub through `gh` and never delays the start. Development builds and direct reviews of local commits skip it. Set `R3_NO_UPDATE_CHECK=1` to skip it for PRs and the inbox too.

## Check the requirements

Run `r3 doctor` from any directory to check your setup. It verifies these items:

- `git` (required). Installed and able to report its version.
- `gh` (required). Installed and logged in to `github.com`.
- `storage` (required). The Cache and State directories are writable.
- `llm` (optional). The active CLI provider is on `PATH` (for `claude`, also logged in, checked with `claude auth status` and no model call), or the required HTTP provider variables (`R3_BASE_URL` and API key) are set. Respects `--provider`, `--model`, `--no-llm`, and saved settings.
- `insights` (optional). `golangci-lint`, `ruff`, `eslint`, `pytest`, and `benchstat` on `PATH`.

`r3 doctor` exits `0` when all required checks pass, and `1` otherwise.

r3 needs:

- `git`. Opening a PR by URL or `owner/repo#N` works from any directory without a local clone, through a cached bare clone. The inbox works anywhere too, and in a clone lists that repository. PR numbers and local commits need a local clone with its `origin` on github.com. r3 never changes your clone's working tree or current branch.
- [`gh`](https://cli.github.com), logged in with `gh auth login`. r3 makes every GitHub call through `gh`, so it uses the same account.
- An agent CLI, logged in, for the LLM features: [`claude`](https://code.claude.com) (the default) or `codex`, which can both make Edits, or `agy`. You can skip it: use an [HTTP provider](configuration.md#llm-providers), or run with `--no-llm` to keep the view without the LLM features.

If `git` or `gh` is missing or logged out, r3 stops and prints the command that fixes it.

Some Insights run tools from the PR. r3 asks you once for each head commit before it runs any of the PR's code. These tools are optional:

- Style and Perf: `golangci-lint` for Go, `ruff` for Python, `eslint` for JavaScript and TypeScript.
- Tests: `go test` for Go, `pytest` for Python.
- Bench: `go` and [`benchstat`](https://pkg.go.dev/golang.org/x/perf/cmd/benchstat).
