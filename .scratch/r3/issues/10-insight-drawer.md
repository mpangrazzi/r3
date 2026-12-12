# 10: Insight drawer and LLM Insights

**What to build:** `space` opens the bottom drawer with the Insight menu scoped to the current selection (Change, Theme or whole PR). This ticket ships the LLM-backed Insights: Explain, Impact, Risks, Ask (free-form prompt), and the LLM halves of Perf and Style. Each runs in the background through the Agent module with read-only tools, shows progress, and returns Findings anchored to file and line. They are rendered in the drawer, and selecting a Finding jumps to its line. Results are cached by (Insight, Change ID). Ask is not cached.

**Blocked by:** 09

**Status:** ready-for-agent

- [ ] App-seam tests: each Insight's recorded `claude` invocation uses read-only tools and the right scope. Canned Findings render and jump to their lines.
- [ ] Two Insights can run at once while navigation continues.
- [ ] Returning to a Change, including after a force-push that only moved it, shows cached Findings with no new `claude` call.
- [ ] Insights are unavailable in degraded mode, with the reason shown.
