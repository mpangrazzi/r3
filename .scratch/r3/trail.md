# r3 build trail

Integration branch: `r3-v1` (from `main` d0bf85b). Flow: /implement-spec (ask-matt) run under poteto-mode principles.

| When | Decision | Why |
|---|---|---|
| 2026-12-12 | Committed the plan to `main`, the prototype to `prototype/layout`, created `r3-v1` | The user approved "let's go"; the prototype stays off main per the prototype skill |
| 2026-12-12 | Started 01 (Opus, worktree) and 02 (Sonnet, worktree) in parallel | They gate everything else; 01 is foundational, 02 is a cheap spike |
| 2026-12-12 | Held 03 | It creates a scratch repo on the user's GitHub account; it only gates 16 |
| 2026-12-12 | One implementer per ticket rather than an arena | The data shapes and seams are fixed by the spec and ADRs, so there is no shape fork to bake off; keeps concurrency at or below 4 agents |
| 2026-12-12 | Merged 02; ADR 0003 now adds `--disallowedTools Bash` for Edits | The spike showed `acceptEdits` runs `touch`/`mv`/`cp` without Bash being allowed. I did not adopt the spike's "refuse untested CLI versions" idea: the re-check script is the safeguard, and a version gate would block every CLI upgrade |
| 2026-12-12 | Merged 01 after re-running vet and tests and reading the real frame from bubbletea PR #1929 | Shapes match the spec. Wrote a shared implementer brief so later prompts are short pointers |
| 2026-12-12 | Started 04 (Opus), 05, 13 and 17 (Sonnet); 19 waits | Four agents at once. 04 is on the critical path (06, 07, 08, 09) and its cgo work is the hardest. Then 05, which gates 07 and 09; 13, which starts the comments chain; and 17 |
| 2026-12-12 | Merged 05. Asked 04 to replace `Analyze(diff, in ...Input)` with one explicit Input carrying blobs, attributes and heads | A variadic "optional" Input is a hidden mode. 04 is changing that signature anyway |
| 2026-12-12 | Merged 13 (threads) and 17 (Inbox). Resolved the tui.go conflict by keeping both sides (the Inbox handles keys before threads), and reset thread and Noise state when the Inbox opens another PR | My chained command committed the conflicted merge with `-a`. It was local only, so I amended it. 17 measured the first Inbox frame at about 85 ms in tmux |
| 2026-12-12 | Started 14 and 19 | 14 is unblocked by 13, and 19 was held until 13 and 17 merged |
| 2026-12-12 | Landed 14 (fast-forward). Added ticket 20 (code-pane line cursor), blocked by 14 and 19 | 13 and 14 both had to target "the top visible row" for lack of a cursor. One cursor ticket fixes c, v, r, R and o together instead of patching each feature |
| 2026-12-12 | Landed 19; started 20 (code-pane cursor) | Real tmux frames on cli/cli #15292 render correctly. Follow-up for the final review: apptest runs tea.Exec through reflect plus unsafe on a private Bubble Tea type, which a Bubble Tea upgrade can break. Acceptable only because it is test-only and the version is pinned |
| 2026-12-12 | Landed 04 (symbols). Its history includes my broken commit 4728d47 (conflict markers), merged into its branch before I amended | The final tree is correct: hooks are single and tests pass. I did not rewrite 04's branch, because replaying it costs more than the problem. **Skip 4728d47 when bisecting.** |
| 2026-12-12 | Started 06 (Signals), 08 (Reviewed marks) and 09 (Goal and Themes, Opus); 07 waits | Four agents with 20. 09 is the agent runner every later LLM ticket uses, so it gets the strongest model |
| 2026-12-12 | Landed 20 (cursor). The old top-row lookups are deleted, not kept alongside. Started 07 | 20 had no real-binary run, so it goes into the combined real-PR check |
| 2026-12-12 | Landed 08 (Reviewed marks). Resolved a one-field conflict in the Model struct with 20 | No real-PR run yet, so it goes into the combined check. The Inbox progress count was skipped (it needs per-PR Change totals) |
| 2026-12-12 | Landed 08. 20 had deleted `nav.scroll`, so I made `n`/`N` reset the cursor instead. **Repeat mistake:** a separate `commit -am` line committed a half-finished merge again. land.sh now has a `--continue` mode and is the only way I commit a merge | Encode Lessons in Structure: the same slip twice means the habit needs a tool, not a promise |
| 2026-12-12 | Landed 07 (ordering and risk) through land.sh, with no conflict. Told 09 to use RankOf and Risky in its overlay | Pure rank function plus a risk table. No real-PR run, so it goes into the combined check |
| 2026-12-12 | Landed 06 (Signals). Checked the "21 over" on cli/cli #15257: real large new functions (`Explain` 218 lines, cyc 32), plus `bindRun 56→56` flagged though unchanged. Added `Signal.Raised()` (over and After > Before); the tree and Theme counts use it. Test first: it failed, then passed | Explain the Number found a real UX defect: complexity the PR did not cause was being blamed on it. The cross-check against real gocyclo and gocognit was blocked here (it runs fetched code), so the user is asked to approve it |
| 2026-12-12 | Landed 09 (Goal and Themes). On glow #1117 the LLM Themes, cursor stability and cache all work. Filed 21 (shallow clones). Started 10 and a read-only real-PR verifier | The verifier covers 05, 07, 08, 13 and 20, which had no real-PR runs, now that the Overview exists |
