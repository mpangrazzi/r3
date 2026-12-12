# 03: Spike: where GitHub accepts suggestion comments

**What to build:** Using a scratch repository and a throwaway PR, determine experimentally what the review API accepts for Suggestions in a **pending Review**: a suggestion on a context line inside a hunk, on a line outside any hunk, a multi-line range spanning two hunks, on the LEFT side, and a suggestion that deletes lines. Record the exact error responses. Also confirm the request shapes r3 will use: create a pending Review with `comments[]` (no `event`), add to it, and submit with a verdict. Write the findings to `docs/research/` and turn them into the precise **Suggestion eligibility** rule in the spec.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] Each placement case has its recorded request and response (status code plus error message).
- [ ] The spec's "Suggestion eligibility" contract is updated to match the evidence.
- [ ] The scratch repo is deleted, or its location is recorded in the findings.
