# 16: Delivering Edits: Suggestion or Commit

**What to build:** An accepted Edit is delivered as a **Suggestion** (added to the pending Review as a comment containing a `suggestion` block) when it meets the Suggestion eligibility rule settled by ticket 03, or as a **Commit**. All accepted-for-commit Edits are combined into one commit per push, with an LLM-drafted message the Reviewer edits, and pushed to the PR's head repo and branch. r3 never force-pushes. If the remote moved, it stops, re-fetches and shows what's new. When the Reviewer can't push (no `maintainer_can_modify`, or an organization-owned fork), only Suggestion is offered, with the reason. When an Edit isn't Suggestion-eligible, only Commit is offered, with the reason.

**Blocked by:** 03, 15

**Status:** ready-for-agent

- [ ] App-seam tests: an eligible Edit becomes one Suggestion comment in the submitted Review; an ineligible one (two files) offers only Commit.
- [ ] The push uses no force flag in any code path (asserted on recorded git invocations), and a moved remote stops the push and re-fetches.
- [ ] Fork cases: a user-owned fork with `maintainer_can_modify` allows Commit; an organization-owned fork or `maintainer_can_modify=false` allows Suggestion only, with the reason.
- [ ] The commit message is shown for editing before the push.
