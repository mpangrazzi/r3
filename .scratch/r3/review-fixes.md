# Final review fixes (one implementer)

Source: `/code-review` of `r3-v1` against `main` on 2026-12-13 (Standards and Spec axes). Fix each item with a test that fails first where the item changes behaviour.

## Behaviour
1. **First paint without the network (story 4).** For a PR whose worktree and metadata are already cached, render from the cache immediately. Run `gh auth status`, `gh api pulls/N` and `git fetch` concurrently after first paint. If the head SHA moved, show a note and reload in place. Cache the PR metadata JSON in the Cache root. Move the budget test's clock to process start (`tui.Open`), with fakes that add latency to `gh` and `git fetch`, so the test fails if network sits in front of first paint.
2. **Push access (Commit eligibility, story 61).** `CannotPush` must also require push access for same-repo PRs (`gh api repos/{o}/{r}` → `permissions.push`, fetched with the PR metadata). Without it, offer Suggestion only, with the reason.
3. **Help scrolls.** The `?` overlay scrolls with `j/k` (and PgUp/PgDn) when it is taller than the terminal, with a "more below" marker.
4. **Enclosing function (story 16).** `+` expands to the enclosing symbol's real range from the tree-sitter symbols (ticket 04), then the whole file. Delete the fixed ±12 fallback, except for files with no symbols.
5. **Agent caps.** Add `--max-turns` per kind to the per-kind table in `internal/agent` (Overview and Insights small, Edit larger). One table, no caller overrides.
6. **Prune on every launch (story 70).** Prune asynchronously on `r3 <n>` too. Prune any cached PR whose state is not open, by asking gh about exactly the cached PR numbers (not "newest 200").
7. **Inbox Reviewed progress.** Store the Change total next to the Reviewed marks, and show `d/t` on Inbox rows for PRs r3 has opened.

## Structure
8. **Store module.** One `internal/store` with `Cache(parts...)` and `State(parts...)` path helpers and `ReadJSON`/`WriteJSON` (atomic). Migrate every caller (overview, insight, bench, edits, drafts, reviewed, consent, worktrees), then delete the duplicated blocks and the scattered `UserCacheDir`/`UserConfigDir` calls. This is the spec's Store module.
9. **Typed run kind.** Give `InsightDef` a typed `Backend` (LLM | Lint | Tests | Bench | Ask). Replace the `run.kind` strings, `switch d.Key` and `d.Name == "Ask"` checks with it.
10. **One model resolver.** One `agent.Model(opts)` replaces the four `cmp.Or(...)` copies. Fix the `--model` help text: it drives every job.
11. **Overview data.** Move `Omitted` and `Total` off `agent.Job` into the Overview's own result.
12. **Small ones.**
   - Add one `Change` method for the +/- counts, used by both callers.
   - Share the git and gh error formatting.
   - Fix the Bench scratch comment and the `Scratch` doc.
   - Pin the Bubble Tea version in a comment on the `apptest` `reflect`/`unsafe` code.

## Spec text (`.scratch/r3/spec.md`)
13. Update these entries to match what was built:
   - Partition contract: unplaced Changes join the Theme holding most of their directory siblings, and "Other" only when no sibling was placed.
   - Keys: Insights on `1`–`8`.
   - Story 24: `u` shows unreviewed Changes, which equals "new or changed since my last review" because a mark clears on any content change.
14. Add a "Known limits (v1)" list to Further Notes:
   - no TS/JS test discovery;
   - symbols arrive in one pass;
   - side-by-side places threads after the paired block and ignores `+`;
   - the highlight cache is per line, bounded by the heap test.
