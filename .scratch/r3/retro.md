# Retro: building r3 (2026-12-12 → 13)

Suggestions for the agent's environment, ordered by severity. None are applied yet.

1. **No guardrail at all.** There is no CI workflow and no pre-commit hook. `gofmt`, `go vet` and `go test` ran only when an agent or land.sh remembered to run them. Add a pre-commit hook (gofmt, vet, `git diff --check`, which also rejects conflict markers) and a CI job running `go vet ./... && go test ./...` including `TestLargePRBudgets`. Two conflicted merges were committed by hand in this session; `git diff --check` in a hook would have refused both.

2. **Fakes hid the worst defect.** The fake `claude` returned clean IDs, so "every Change lands in Other" passed every test and was found only by a real run. Add a contract fixture: record one real `claude -p` Overview and Insight output per CLI version (the spike's re-check script is the pattern), and make the App-seam fakes replay those recorded outputs, not hand-written ideal JSON.

3. **Real-binary checks were optional in practice.** Of 22 tickets, about 9 skipped the tmux run the brief asked for, and both real defects of the final verification came from paths only tests had touched. Ship a lever: a committed `scripts/smoke.sh <repo> <pr>` that builds r3, drives a scripted key sequence under tmux, and saves frames. A real-surface check then costs one command, and the brief can require its output path.

4. **The merge tool lives in a scratchpad.** `land.sh` (refuses to commit unless gofmt, vet and tests pass; stops on conflicts; `--continue`) is in a session scratch directory that a reboot deletes. Commit it as `scripts/land.sh`.

5. **No navigation pointers in the repo.** Every agent was told by prompt where the glossary, ADRs, spec, research notes and brief are. Add a short `CLAUDE.md` holding only pointers: GLOSSARY.md, docs/adr, .scratch/r3/spec.md, the brief, the two test seams, and `scripts/land.sh`.

6. **Standards sit in the implementer's context, not the reviewer's.** The rules (analysis stays pure, no single-implementation interfaces, glossary terms, one table per registry) live in the implementer brief. Move the judgement calls to `CODING_STANDARDS.md` for the review agent. Turn the mechanical ones into checks: a test asserting `internal/analysis` imports no `os/exec`, `os` or `net`, and a grep check for glossary "_Avoid_" words in identifiers and prompts, which would have caught "groups" and "patch".

7. **The full test suite is slow (about 110 s).** Agents ran it many times per ticket. Make App-seam tests `t.Parallel()` where they share nothing, and keep `TestLargePRBudgets` out of `-short`, so the inner loop is fast and CI still runs everything.

8. **Rate limits stalled the fleet twice.** Five agents died mid-ticket at the account limit, and one lost its worktree. Cap concurrency at three for Opus-heavy phases, and tell implementers to commit WIP early so a stop loses nothing.
