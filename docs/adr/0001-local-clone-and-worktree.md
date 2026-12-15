# Run inside a local clone, review in a dedicated worktree

r3 must be run inside a local clone of the repository. It fetches `pull/N/head` into a cached git worktree and reads diffs and file contents from git; the GitHub API is used only for PR metadata, comments and Review submission. An API-only design would work anywhere, but it is too slow for the "instant" bar and can't support symbol parsing, running linters or tests, or agent Edits. GitHub only; no other forges in v1. A local commit or commit range can also be reviewed read-only, from git alone, without `gh`.
