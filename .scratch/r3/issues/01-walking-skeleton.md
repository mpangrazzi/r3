# 01: Walking skeleton: open a PR in the Split layout

**What to build:** Inside a local clone, `r3 <number|url>` fetches the PR head into a cached worktree (ADR 0001) and opens the Review screen in the Split layout chosen in the prototype: a header line, a Goal bar (showing the PR title until an Overview exists), a left tree of Themes → Changes, a right code pane with a chroma-highlighted diff, and a status line. In this ticket Changes are raw diff hunks and Themes are directories. Navigation is `j/k`, `l/enter`, `h/esc` and `q`. If `git` or `gh` is missing or `gh` isn't logged in, r3 exits with the exact fix command. This ticket also sets up the **App seam** test harness: a temporary git repo fixture with base and head commits, fake `gh` and `claude` executables first on `PATH` that return canned JSON and record their calls, and helpers that send keys and read the plain-text frame.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] Go module on Go ≥ 1.26 with Bubble Tea v2, Lip Gloss v2 (`charm.land/...`), chroma v3 and go-gitdiff.
- [ ] `r3 123` and `r3 https://github.com/o/r/pull/123` both open the PR when run inside its clone. Outside a clone, a clear error.
- [ ] The PR head is fetched via `pull/N/head` into a worktree under the cache root; a second open reuses it. The user's own working tree and branch are untouched.
- [ ] PR metadata (title, author, stats) shows while the first fetch is in progress.
- [ ] Split layout renders at exact terminal dimensions at 100×30 and 160×45 (App-seam test, like the prototype's dump check).
- [ ] Missing `git`/`gh` or logged-out `gh` → exits non-zero, printing the fix (e.g. `gh auth login`).
- [ ] App-seam harness exists and at least one test drives navigation by keys and checks the frame and the recorded `gh` calls.
