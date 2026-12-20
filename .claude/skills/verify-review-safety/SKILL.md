---
name: verify-review-safety
description: Exhaustively checks r3's TUI state-machine safety invariants for quick approve and merge arming, cross-PR session and edit isolation, and edits blocked while sending. Use before or after changing `internal/tui/{tui,keys,review,refresh,agents,session_page,edit,delivery,threads}.go`.
disable-model-invocation: true
---

# Verify review safety

This skill checks five safety promises in r3's terminal UI (`internal/tui`). It drives the real `Model.Update` and `Model.status` methods across every reachable order of user keys and async result messages inside a small bounded world.

Run this command from the repository root:

```sh
go test -v -run TestVerifyReviewSafety ./internal/tui
```

The checker lives in [verify_safety_test.go](../../../internal/tui/verify_safety_test.go). It runs in about 2 seconds with no network, no `git` subprocesses, and no extra tools beyond Go 1.26 (`go.mod` specifies `go 1.26.0`, and this machine runs `go1.27.5`). Neither Java (only the macOS `/usr/bin/java` stub is present) nor TLC nor `mise` is installed here. A Go breadth-first search over the real `*Model` avoids drift between a hand-written TLA+ spec and the Go code, and it needs no extra runtime dependency.

## Safety invariants

Each invariant prevents a specific harm to the reviewer.

1. **NoSilentArming.** Whenever `Y` (quick approve) or `M` (quick approve and merge) is armed for a second press, the stripped footer from `m.status()` must show the confirmation text (`again approves` or `again approves and merges`). Without this promise, a stale review error, thread error, background session note, or PR switch hides the warning, and the next `Y` or `M` acts on GitHub unexpectedly.
2. **NoApproveOrMergeOnStaleOrDisarmedHead.** Pressing `Y` or `M` may return an approve or merge command only when the previous state had that exact key armed, the PR number and head SHA did not change after arming, and no other key, refresh, or PR switch happened after arming. Without this promise, a reviewer can approve or merge a different PR or a commit head they never saw.
3. **NoCrossPRSessionContamination.** Delivering `sessionSentMsg` for PR #1 at head `h1` after switching to PR #2 or moving PR #1 to head `h2` must not change `m.rv.draft.Comments`, `m.rv.draft.Summary`, or `m.ed.list`. Without this promise, comments or fixes from one PR or commit head leak into another PR's pending review or Edit queue.
4. **NoCrossPREditOrLeftoverContamination.** Delivering `editAppliedMsg`, `editRevertedMsg`, or `leftoversMsg` for PR #1 at head `h1` after switching to PR #2 or moving PR #1 to head `h2` must not change `m.ed.list` or `m.ed.show`. Without this promise, an in-flight apply, revert, or leftover patch mutates the wrong PR's or wrong head's Edit state.
5. **NoConcurrentMutationWhileSending.** While `m.ag.busy["s1"] == "sending"` on the session page, pressing `c`, `f`, `s`, or `e` must not change `m.ag.reviews["s1"].Decisions`, `Findings[0].Text`, or open `m.ag.p.text.on`. Without this promise, the reviewer edits a Finding or decision after its send snapshot was already dispatched.

## Coverage record

`sync_commit: 391d9f9`

Covered files and functions:

- `internal/tui/tui.go`: `Model.Update`, `Model.disarm`, `Model.resetForPR`, `Model.status`, `Model.statusWith`, `Model.overlayStatus`
- `internal/tui/keys.go`: `Model.twice`, `Model.viewKey`
- `internal/tui/review.go`: `Model.reviewUpdate`, `Model.approve`, `Model.merge`, `Model.readingKey`, `Model.reviewStatus`
- `internal/tui/refresh.go`: `Model.refreshed`
- `internal/tui/agents.go`: `Model.agentsUpdate`, `Model.agentsKey`, `Model.changed`, `Model.agentsOff`
- `internal/tui/session_page.go`: `Model.pageUpdate`, `Model.pageKey`, `Model.send`
- `internal/tui/edit.go`: `Model.editUpdate`, `Model.acceptEdit`, `Model.stopEdits`
- `internal/tui/delivery.go`: `Model.deliveryUpdate`, `Model.adoptLeftovers`, `Model.deliverKey`, `Model.takeOut`
- `internal/tui/threads.go`: `Model.threadUpdate`, `Model.threadStatus`

## Bounds and what is not covered

The checker explores this fixed world with `verifyMaxDepth = 8` and `verifyMaxStates = 20000`. At `sync_commit: 391d9f9`, the search finishes all 8 levels without hitting the state cap (13,698 states and 93,343 transitions, all 5 invariants passing).

World model:

- Two non-author PRs on a local clone (`Bare: false`): PR #1 with heads `h1` and `h2`, and PR #2 with head `h9`.
- One Agent Session `s1` on PR #1 with one Finding decided `comment` (unsent), plus optional in-flight `sessionSentMsg` carrying one comment, one summary, and one fix.
- One Edit `e1` on PR #1 starting in `ready`, optional in-flight `editAppliedMsg` and `editRevertedMsg` dispatched via real `a` and `D`, `X`, `X` keys with captured `applyHead`/`revertHead` (exploring both `h1` and `h2` edit transitions plus stale `h1 -> h2` deliveries), plus an in-flight `leftoversMsg` from `h1`.
- Error and background inputs: `c` on a line with no comment target, `draftSavedMsg` error, `threadsMsg` error, `noteMsg("background update")`, `refreshedMsg` (same head, moved head `h2`, and error), `sessionsMsg` moving `s1` from `working` to `done`, and `stackSwitchMsg` switching to PR #2 followed by `loadedMsg`.

Not covered:

- Live GitHub API calls, HTTP retries, and real `git` or `claude` subprocesses. Returned `tea.Cmd` closures are inspected for non-nil only and never executed.
- Disk persistence errors beyond synthetic `draftSavedMsg{err}`.
- Multiple concurrent Agent Sessions, multiple Edits, or author-owned PR merge paths (`ViewerDidAuthor: true`).
- Sequences longer than 8 transitions.
- Terminal widths where `barLine` truncates long confirmation notes. The checker fixes `m.w = 120` and `m.h = 30`.
- `Model.deliver` and `Model.push` (`deliveredSugsMsg`, `pushedMsg`), `reviewView()`, `inboxView()`, `actedMsg`, and `X`/`g` arming are covered by unit tests rather than the BFS model.
- `overlayStatus()` rendering while an overlay is open. `NoSilentArming` checks `m.status()`.

A pass covers only this world and bound, not the entire application.

## Verified baseline at `sync_commit: 391d9f9`

All five invariants pass across all 13,698 states and 93,343 transitions at `391d9f9`, including under `go test -race`. When first run against `b170f8c`, the checker caught four real bugs fixed in `392b27d`; `e21fb1b` separated `m.armedNote` from `m.note`, added `m.disarm()`, added `pr` and `head` guards on `deliveredSugsMsg` and `pushedMsg`, and proved two scratch breaks fail on the green baseline; `391d9f9` added `m.disarm()` on `actedMsg` and matched-SHA `pushedMsg` handling.

## Check a change

1. Inspect whether your diff touches any covered file:

```sh
git diff 391d9f9 -- internal/tui/tui.go internal/tui/keys.go internal/tui/review.go internal/tui/refresh.go internal/tui/agents.go internal/tui/session_page.go internal/tui/edit.go internal/tui/delivery.go internal/tui/threads.go
```

2. If the diff is empty, you can skip the check unless you changed a helper those functions call (such as `app.Draft` or `app.SessionReview`).
3. If the diff touches a covered function, run `go test -v -run TestVerifyReviewSafety ./internal/tui`.
4. Read each violation line. Each violation prints the invariant, the root-cause action in brackets, the exact state delta, and the shortest numbered sequence of actions from the initial state.
5. Classify every new failure:
   - Real bug: the counterexample uses only actions a real user or background goroutine can produce, and the final state breaks the plain-English promise. Leave the invariant alone and report or fix the product code.
   - Modeling or harness error: the counterexample injects an impossible precondition (for example, `editRevertedMsg` before an Edit was accepted) or asserts text the product intentionally changed. Fix the harness action guard or expectation and explain why.
6. Update `internal/tui/verify_safety_test.go` whenever an intended code change adds a new async message, overlay guard, or status priority rule affecting these five promises.
7. Move `sync_commit` forward only after you run the checker against the new commit and confirm that `verify_safety_test.go` accurately describes the covered functions there. If changes drift past `sync_commit` without being rechecked, run `/maintain-formal-verification-skill` to bring this skill back in line.
