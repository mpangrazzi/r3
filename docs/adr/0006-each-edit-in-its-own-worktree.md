# Each Edit runs in its own temporary worktree

Edits run in the background and can be queued, so each one runs `claude -p` in a temporary worktree taken from the PR head rather than in the shared PR worktree. Accepting an Edit applies its diff as a patch to the PR worktree. A patch that no longer applies is reported as a conflict to re-run, never merged silently. Running Edits one at a time would avoid the extra worktrees but would block the Reviewer, and running them concurrently in one worktree corrupts files. r3 never force-pushes.
