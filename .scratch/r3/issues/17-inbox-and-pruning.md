# 17: Inbox and worktree pruning

**What to build:** `r3` with no arguments, inside a clone, opens the Inbox with three sections: "Requested from you" (`user-review-requested:@me`), "Requested from your teams" (`review-requested:@me` minus direct requests) and "Your PRs". Each row shows the number, title, author, age, size and Reviewed progress if r3 has seen the PR before. Typing fuzzy-filters the list, and `enter` opens the Review screen, which returns to the Inbox on `q`. On launch, r3 prunes cached worktrees and cache entries of PRs that are merged or closed. State is never pruned.

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] App-seam test with a fake `gh`: a PR requested both directly and via a team appears only under "Requested from you".
- [ ] The fuzzy filter matches on title, author and number.
- [ ] Pruning removes worktrees for closed PRs and leaves open ones and all State intact.
- [ ] The Inbox renders within the 200 ms budget from cached data and then refreshes in the background.
