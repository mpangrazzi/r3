# 09: Goal and Themes from the agent

**What to build:** The Agent module and its first job, the Overview. When a PR opens, r3 builds the digest described in the spec (PR title and body; per non-Noise Change: ID, signature, file, kind, stats, Signals, first ~20 diff lines; hard token cap that drops the lowest-ranked Changes first and says so), runs isolated `claude -p` (ADR 0003, flags confirmed by ticket 02) with the Overview JSON schema on a fast model, and overlays the result. The Goal bar fills in and the Themes are replaced in place, keeping the cursor on the same Change. Post-processing enforces the partition: unknown IDs are dropped, duplicates keep their first assignment, leftovers go to "Other", Noise is appended last. Results are cached by head SHA. Without `claude`, or with `--no-llm`, r3 stays in the deterministic view and shows why. `--model` and `R3_MODEL` choose the model.

**Blocked by:** 02, 04, 05

**Status:** ready-for-agent

- [ ] App-seam tests with a fake `claude`: the recorded invocation includes the isolation flags, the tool allowlist, the JSON schema and the worktree as its working directory; a canned result renders the Goal and Themes.
- [ ] The UI is interactive while the Overview runs (keys handled during a deliberately slow fake).
- [ ] Partition enforcement is tested: an unknown ID, a duplicate ID and a missing ID.
- [ ] Reopening at the same head SHA makes no `claude` call.
- [ ] A missing `claude`, a failed run (no `structured_output`) and `--no-llm` each leave a working deterministic view with a visible reason.
- [ ] The digest for a 1,000-Change fixture stays under the token cap and contains the "truncated" notice.
