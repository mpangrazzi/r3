# Run inside a local clone, review in a dedicated worktree

**Status:** amended. A PR given by URL or `owner/repo#N` no longer needs a local clone: r3 fetches it into a bare clone of its own in the Cache. Agent Sessions still need one. The rest still holds.

r3 must be run inside a local clone of the repository. It fetches `pull/N/head` into a cached git worktree and reads diffs and file contents from git; the GitHub API is used only for PR metadata, comments and Review submission. An API-only design would work anywhere, but it is too slow for the "instant" bar and can't support symbol parsing, running linters or tests, or agent Edits. GitHub only; no other forges in v1. A local commit or commit range can also be reviewed read-only, from git alone, without `gh`.
