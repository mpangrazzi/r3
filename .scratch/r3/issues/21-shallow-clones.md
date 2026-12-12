# 21: Work in shallow clones

**What to build:** r3 fails in a shallow clone: `git merge-base` errors in the checkout step because the history between the base branch and the PR head is missing. Found by ticket 09 on a `--depth`-cloned repo. When the merge-base can't be found and the clone is shallow, r3 deepens only what it needs (fetch the PR head and base with enough depth, or `--deepen` in steps until a merge-base exists) and tells the Reviewer what it is doing. It never runs `--unshallow` on a huge repo without saying so.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] App-seam test: a shallow clone of the fixture origin opens the PR, and the recorded git calls show a bounded deepen, not a full unshallow.
- [ ] A non-shallow clone makes no extra fetch.
- [ ] If deepening still finds no merge-base, the error names the fix (`git fetch --unshallow`).
