# 16: Delivering Edits: Suggestion or Commit

**What to build:** An accepted Edit is delivered as a **Suggestion** (added to the pending Review as a comment containing a `suggestion` block) when it meets the Suggestion eligibility rule settled by ticket 03, or as a **Commit**. All accepted-for-commit Edits are combined into one commit per push, with an LLM-drafted message the Reviewer edits, and pushed to the PR's head repo and branch. r3 never force-pushes. If the remote moved, it stops, re-fetches and shows what's new. When the Reviewer can't push (no `maintainer_can_modify`, or an organization-owned fork), only Suggestion is offered, with the reason. When an Edit isn't Suggestion-eligible, only Commit is offered, with the reason.

**Blocked by:** 03, 15

**Status:** done

- [x] App-seam tests: an eligible Edit becomes one Suggestion comment in the submitted Review; an ineligible one (two files) offers only Commit.
- [x] The push uses no force flag in any code path (asserted on recorded git invocations), and a moved remote stops the push and re-fetches.
- [x] Fork cases: a user-owned fork with `maintainer_can_modify` allows Commit; an organization-owned fork or `maintainer_can_modify=false` allows Suggestion only, with the reason.
- [x] The commit message is shown for editing before the push.

**Notes (implementation):** `analysis.SuggestionFor` implements the spec's eligibility rule, which spike 03 settled (one file, contiguous changed lines, whole replaced range inside one RIGHT-side hunk of the PR diff, and the Edit's lines must read as the PR head does there). Accepted Edits are now applied to the PR worktree's files and index, so the index is the ledger of accepted, undelivered Edits: a Commit commits exactly the index, and on open a non-empty `git diff --cached HEAD` becomes an accepted Edit "accepted in an earlier session" that D delivers or discards and that new Edits start from.
