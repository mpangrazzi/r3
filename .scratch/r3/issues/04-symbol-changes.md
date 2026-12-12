# 04: Changes are symbols

**What to build:** Changes become modified symbols (ADR 0004). Both sides of each changed file are parsed with the official go-tree-sitter bindings (Go, Python, JavaScript, TypeScript, TSX as separate grammars, pinned to a commit), and each hunk is mapped to the enclosing function, method or type. Edits outside any symbol, and other languages, fall back to hunks. Each Change gets a kind (added, modified, deleted, renamed), a content-hash ID (ADR 0005: symbol identity plus normalized diff lines, stable when only lines move), and word-level spans for intra-line highlighting. The tree shows symbol names. Parsing runs in a worker pool and streams into the tree.

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] Analysis-seam tables: for each supported language, a fixture diff produces the expected symbol Changes, including a hunk spanning two functions (two Changes) and a top-level edit (hunk fallback).
- [ ] A Change ID is unchanged when the same edit is moved down by 50 lines, and changes when one character of the edit changes.
- [ ] The code pane highlights the changed words within modified lines.
- [ ] Every tree-sitter object is closed (no leaks under a parse-loop test).
- [ ] The tree is navigable before parsing finishes on a 200-file fixture (App seam).
