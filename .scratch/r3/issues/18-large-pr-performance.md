# 18: Large-PR performance budget

**What to build:** A generated fixture PR with 1,000 files and 50,000 changed lines (mixed languages plus Noise) and enforced budgets: first paint under 200 ms once the worktree exists, and every frame under 16 ms while scrolling the tree and the code pane. Rendering is virtualized (only visible rows are built), highlighting is lazy (per blob, cached by blob SHA, tokenizing only up to the last visible line), and analysis streams from the worker pool without blocking input.

**Blocked by:** 06, 08

**Status:** ready-for-agent

- [ ] The fixture generator is deterministic and runs in tests.
- [ ] Benchmarks measure first paint and per-frame cost while scrolling and fail above the budgets.
- [ ] Memory stays bounded (no full-PR highlighted text kept in memory); the ceiling is recorded in the benchmark output.
- [ ] Profiling notes for the hottest path are added to the ticket on completion.
