# 15: Edits

**What to build:** `e` on lines, a Change or a Theme opens an instruction prompt. Each Edit runs isolated `claude -p` (ADR 0003, Edit allowlist with `acceptEdits`) in its own temporary worktree taken from the PR head (ADR 0006), in the background. Several can be queued and a status indicator shows them. When one is ready, the Reviewer gets a notification and sees the Edit's diff in the code pane, then accepts it, discards it, or retries with a refined instruction. Accepting applies the diff as a patch to the PR worktree. If it doesn't apply, it's flagged as a conflict to re-run. From the drawer, a Finding becomes an Edit (instruction prefilled) or a Draft Comment (text prefilled) with one key each.

**Blocked by:** 10, 14

**Status:** ready-for-agent

- [ ] App-seam tests with a fake `claude` that writes files: the invocation uses the Edit allowlist and the temporary worktree as its working directory, and never `Bash`; the PR worktree is unchanged until accept.
- [ ] Two queued Edits touching the same lines: accepting the first succeeds and the second is flagged as a conflict, never applied.
- [ ] Discarding removes the temporary worktree; no temporary worktrees outlive their Edit.
- [ ] Finding → Draft Comment and Finding → Edit prefill correctly.
