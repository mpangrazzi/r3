# Develop r3

Build, test, and contribute to r3.

## Build and test

```sh
go build -o r3 .
gofmt -l .
go vet ./...
go test ./...
```

The full test suite takes a few minutes. `TestLargePRBudgets` checks first paint, frame time, and memory on a generated 1,000-file PR. It skips itself when `CI` is set, because shared runners are too slow for its time limits.

`TestLiveIsolation` runs the real `codex` and `agy` CLIs against a hostile worktree. It spends model calls and needs both CLIs logged in, so it runs only when you ask for it, and never in CI. Run it after you upgrade either CLI:

```sh
R3_LIVE_AGENTS=1 R3_LIVE_CODEX_MODEL=gpt-6-luna go test ./internal/agent -run Live -v
```

The same command runs `TestLiveClaudeStaysInTheWorktree`, which checks that no `claude -p` job can use a shell or touch files outside its worktree, even when your settings allow everything.

The tests use two seams plus the local web UI suite:

- **App seam** in `internal/apptest`: the real TUI against a real temporary git repository, with fake `gh` and `claude` programs first on `PATH`. Tests send keys and check the rendered screen and the recorded calls.
- **Analysis seam** in `internal/analysis`: a pure function from the diff and files to the Review model, with table-driven tests. It never runs commands or touches the network or the disk.
- **Web UI** in `internal/web`: embeds static HTML, CSS (with self-contained MIT-licensed OKLab design tokens in `internal/web/static/app.css`), and vanilla JS with no Node build step. `internal/web/server_test.go` verifies loopback security guards, SSE updates, Draft Comments, threads, and review submission.

## Contribute

Issues and pull requests are welcome. Before you open a PR, check that `gofmt -l .` prints nothing and that `go vet ./...` and `go test ./...` pass. CI runs the same checks on Linux and macOS. Use the terms in [GLOSSARY.md](../GLOSSARY.md) in code and UI text. To record a decision that is hard to undo, add an ADR to `docs/adr`.
