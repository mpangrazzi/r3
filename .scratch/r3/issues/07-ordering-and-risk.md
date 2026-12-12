# 07: Deterministic ordering and risk markers

**What to build:** Without any LLM, Themes and the Changes inside them are ordered by review importance: public API or exported signature changes > logic > tests > config/docs > Noise, with size as the tiebreak. Changes touching sensitive areas (auth, crypto, migrations, SQL, concurrency primitives, permissions, secrets handling) get a risk marker, as do Themes containing them. Risk does not change the order.

**Blocked by:** 04, 05

**Status:** ready-for-agent

- [ ] Analysis-seam test: a fixture with one exported signature change, one internal logic change, one test, one doc change and one lockfile orders them in that sequence.
- [ ] The risk rules are a small, readable table; tests cover the path-based and symbol-based hits and a non-hit.
- [ ] Markers render in the tree and in the code pane header (App seam).
