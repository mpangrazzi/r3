# 05: Noise

**What to build:** Analysis classifies Changes that need no human reading as Noise: lockfiles (go.sum, package-lock.json, pnpm-lock.yaml, yarn.lock, poetry.lock, uv.lock, Cargo.lock, …), generated files (`linguist-generated` in `.gitattributes`, "Code generated … DO NOT EDIT." headers), vendored paths (`linguist-vendored`, `vendor/`, `node_modules/`), pure renames and whitespace-only changes. Noise is a single Theme, always listed last and collapsed, showing a one-line summary per file (kind and +/− counts) instead of its diff.

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] Analysis-seam table covers every Noise category plus negatives (a hand-written file named `generated.go` without the header is not Noise).
- [ ] Noise is always the last Theme and is skipped by "next unreviewed".
- [ ] Opening a Noise Change shows its summary line, and the full diff is still reachable with one key.
