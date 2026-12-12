# 12: Bench Insight (Go)

**What to build:** For Go Changes covered by existing benchmarks, the Bench Insight runs `go test -bench <matching> -count=10` on base and on head (each in its own worktree), compares them with benchstat (`-format csv`) and shows the table in the drawer. `~` means "no detectable change", and significant regressions are highlighted. Before starting, it shows the matched benchmarks and an estimated duration. It only appears when matching benchmarks exist, requires consent (ADR 0007), and is cancellable. Results are cached by (base SHA, head SHA).

**Blocked by:** 11

**Status:** ready-for-agent

- [ ] The Bench Insight is hidden when no benchmark matches the changed symbols.
- [ ] Parsing benchstat CSV is tested on fixtures covering a regression, an improvement, `~` and a "need >= 4 samples" warning.
- [ ] Cancelling stops both runs and leaves no stray processes.
- [ ] Re-running at the same SHAs uses the cache.
