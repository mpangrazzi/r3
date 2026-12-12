# 13: Existing review threads

**What to build:** Existing review threads are fetched via GraphQL (with resolved and outdated state) and rendered inline under the lines they're attached to. Resolved threads are collapsed to one line, and outdated threads are marked. On a thread, `r` replies (typed in an inline input) and `R` resolves or unresolves. The tree shows a thread count per Change.

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] App-seam tests with a fake `gh`: threads render at the right lines; reply and resolve send the expected GraphQL mutations.
- [ ] Threads on lines outside every Change render under the closest Change, in an "elsewhere" block.
- [ ] A failed mutation shows an error and keeps the typed reply text.
