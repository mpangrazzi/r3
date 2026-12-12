# 11: Command Insights and consent to run PR code

**What to build:** The Insights that execute the PR's code or configuration: Style and Perf run the repo's linters with performance rule sets (golangci-lint `prealloc`/`perfsprint`, ruff `PERF`, eslint where configured) restricted to changed lines and merged with the LLM half from ticket 10; Tests finds the tests that exercise the Change and can run them. Before the first such run for a head SHA, r3 asks for consent (ADR 0007), with a louder prompt for fork PRs. Consent is recorded in the State root. Linters and test runners that aren't installed are reported, not errors.

**Blocked by:** 10

**Status:** ready-for-agent

- [ ] App-seam test: no linter or test process starts before consent. After consent, a new head SHA asks again.
- [ ] Linter output outside the changed lines is filtered out (fixture with pre-existing lint errors).
- [ ] The Tests Insight reports "no tests found" honestly, and runs the selected tests in the worktree with output streamed in the drawer.
- [ ] A missing linter shows "golangci-lint not installed", not a crash.
