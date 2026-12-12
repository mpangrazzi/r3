# 19: View extras

**What to build:** Smaller navigation features from the spec: `s` toggles side-by-side diff when the terminal is at least ~160 columns (otherwise it says why), `?` opens a help overlay listing every key, `:` opens a command palette with fuzzy-matched commands, `/` searches Change symbols, file paths and diff text with `n`/`N` through matches while searching, `o` opens the current line in `$EDITOR` inside the PR worktree, and the code pane can expand a Change to the whole enclosing function and then the whole file.

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] App-seam tests for each key: the frame shows the expected overlay or view at 100 and 180 columns.
- [ ] `o` runs `$EDITOR` with the worktree file and line (recorded via a fake editor) and the TUI is restored afterwards.
- [ ] Search finds a symbol, a path and a diff-text match, and `esc` returns to the prior position.
- [ ] Expanding to the full file is fast on a 5,000-line file (lazy highlighting).
