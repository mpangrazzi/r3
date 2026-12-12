# 14: Draft Comments and submitting the Review

**What to build:** `c` writes a Draft Comment on the current line, or on a range selected with visual mode, in an inline editor. Draft Comments are saved in the State root immediately and survive restarts. A pending-review screen lists all Draft Comments (and later Suggestions) for editing or deletion. Submitting asks for a verdict (approve, request changes, comment) and a summary, then sends one Review: a pending Review with `comments[]`, then submit with the verdict.

**Blocked by:** 13

**Status:** ready-for-agent

- [ ] App-seam test: 2 Draft Comments (one single-line, one multi-line) → exactly one review creation with the correct `line`/`start_line`/`side` values, then one submit call.
- [ ] Killing r3 mid-review and reopening shows the unsent Draft Comments.
- [ ] Request changes or comment without a summary is blocked with a message (GitHub requires the body).
- [ ] After a successful submit the drafts are cleared, and they are kept if the submit fails.
