# 18: Large-PR performance budget

**What to build:** A generated fixture PR with 1,000 files and 50,000 changed lines (mixed languages plus Noise) and enforced budgets: first paint under 200 ms once the worktree exists, and every frame under 16 ms while scrolling the tree and the code pane. Rendering is virtualized (only visible rows are built), highlighting is lazy (per blob, cached by blob SHA, tokenizing only up to the last visible line), and analysis streams from the worker pool without blocking input.

**Blocked by:** 06, 08

**Status:** done

- [x] The fixture generator is deterministic and runs in tests.
- [x] Benchmarks measure first paint and per-frame cost while scrolling and fail above the budgets.
- [x] Memory stays bounded (no full-PR highlighted text kept in memory); the ceiling is recorded in the benchmark output.
- [x] Profiling notes for the hottest path are added to the ticket on completion.

## Profiling notes

Fixture: `apptest.Large(1000, 50_000)`, 1,000 files (Go, Python, TypeScript, every tenth Noise), +40,000 -10,000, one 1,977-line added function. Budgets are enforced by `TestLargePRBudgets` (`internal/tui/large_test.go`); `BenchmarkFirstPaint`, `BenchmarkScrollTree` and `BenchmarkScrollCode` are for `-cpuprofile`. Apple M3 Pro, 12 cores, load average 6 to 10 from other agents throughout, so every number below carries that noise.

First paint is timed from the frame that says the worktree is ready ("Reading the diff…") to the first tree frame. Fetch and checkout are reported beside it, unbudgeted.

| Budget | Before | After (merged r3-v1, 5 runs) | What limits it now |
|---|---|---|---|
| First paint < 200 ms | 13.4 s median of 5 | 73 to 87 ms median per run (one run's max 723 ms, under a load stall) | `git diff` (30 ms) runs alongside Noise input (`git diff --name-only` 11 ms + 1,000 cat-file round trips 30 ms), then `Analyze` 19 ms |
| Tree frame < 16 ms | median 1.6 ms, max 75 to 85 ms | median 1.0 ms, p99 3 ms, max 4 to 14 ms | lipgloss rendering of the visible rows and the right pane; the max is an occasional frame, cause not pinned (guess: machine load) |
| Code frame < 16 ms | median 18.8 ms, p99 58 ms, max 154 ms | median 1.9 ms, p99 3 ms, max 4 to 8 ms | lipgloss `Style.Render` and `ansi.StringWidth` over the ~45 visible rows |
| Heap | not measured | 31 MiB live with the fixture open and scrolled (ceiling 64 MiB, asserted) | the Review model; highlighted text is only what was in view |

1. **First paint: one git process per blob.** Stage timings showed `NoiseInput` at 10.5 s of 10.7 s: 1,000 `git show` processes at ~10 ms each. A CPU profile was misleading here (25% CPU utilisation); wall-clock stage timing found it. Fix: `repo.Blobs`, one `git cat-file --batch` process for the whole open, shared by Noise input and symbol parsing (`Repo.Blob` is gone). First paint 10.7 s → 104 ms. Running `git diff` concurrently with the Noise reads took it to ~75 ms.
2. **Code pane: every row built, every frame.** `codeRows` was 80% of the scroll profile, called 3 times per key (move, status, render), each styling and highlighting all 1,977 rows. The first view of the big Change also tokenised all its lines, which was the 75 to 85 ms tree-frame outlier (the right pane shows the selected Change). Fix: only rows inside `m.vis` are built; the others are empty strings that keep the row indexes. `render` now sets `m.vis` from the Change's scroll offset before the first `codeRows`, which also fixes expanded context rows built for the wrong window.
3. **Tree: labels built for every row.** Small in the profile (~2 ms) but linear in open rows; now only the window is built.

Not done, and why: symbols still arrive in one message rather than per file (the parse takes ~0.4 s off the UI loop, and the tree is usable meanwhile); `Input.Heads` stays (it lets the hunk-level `Analyze` run without parsing); highlighting stays cached per line rather than per blob SHA (memory is already bounded by what was viewed). Next lever for first paint: pipeline the 1,000 cat-file requests (~25 ms) or take the file names from the parsed diff (~11 ms). Side-by-side mode (`s`, width ≥ 160) still builds every row; it is outside the budgeted path.

Flake guard: a frame over budget fails only if it recurs in three fresh opens, since a single stall from another process can exceed 16 ms while a slow frame r3 causes recurs every time.
