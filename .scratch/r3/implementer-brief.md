# Implementer brief (applies to every r3 ticket)

Read `/Users/michele.pangrazzi/.claude/skills/poteto-mode/SKILL.md`, its Principles, Comments and "Writing the reply" sections, and apply them. Do not run its playbooks or spawn subagents. You own your diff.

1. Confirm your worktree is based on `r3-v1` (`git merge-base --is-ancestor r3-v1 HEAD`), else `git reset --hard r3-v1`.
2. Read your ticket in `.scratch/r3/issues/`, the relevant parts of `.scratch/r3/spec.md`, `GLOSSARY.md`, the ADRs your ticket names, and the research notes in `docs/research/`.
3. Read the existing code before writing. Packages: `internal/{analysis,repo,github,tui,apptest}`. Analysis stays pure (no I/O). git and gh are subprocesses behind `internal/repo` and `internal/github`. No single-implementation interfaces. Smallest code that meets the acceptance criteria.
4. Build test-first with the `tdd` skill (Skill tool, `mattpocock-skills:tdd`) at the two seams:
   - **App seam** (`internal/apptest`, tests in package `tui_test`): `h := apptest.New(t, apptest.PR{...})`, `h.Reply(tool, apptest.Reply{Args, Stdout, Stderr, Code})` (args-prefix match, newest wins), `h.Calls(tool)`, `h.Remove(tool)`, `h.Git(dir, ...)`, `h.Open`/`h.Start`, then `s.Keys(...)`, `s.Settle()`, `s.Frame()`. `Settle` drains commands, so never schedule a repeating tick in a path tests take.
   - **Analysis seam**: table tests on `analysis.Analyze`.
   Assert observable behavior: frames, recorded gh/claude calls, files on disk. For each new test, break the code once by hand and confirm the test fails.
5. Many tickets run in parallel and merge into `r3-v1`. To keep merges cheap, put new behavior in new files where that is natural, and keep edits to shared files (`internal/tui/tui.go`, `internal/analysis/analysis.go`) small and local.
6. Before reporting done: `go vet ./...` and `go test -count=1 ./...` pass. If the ticket changes what the user sees, run the real binary under tmux (`stty oxtabs` first, 160×45) in a scratch clone of a public repo with an open PR, and save the captured frame in `/private/tmp/claude-502/s/150878161555/scratchpad/` as evidence. Never push anywhere. Clean up any `~/Library/Caches/r3` worktrees your run created.
7. Commit in small verified steps with no attribution lines. Set your ticket's `**Status:**` line to `done`. Merge the current `r3-v1` tip into your branch last.
8. Report in under 20 lines: branch and SHA, what was built, test results, evidence paths, deviations and why, and notes for later tickets.
