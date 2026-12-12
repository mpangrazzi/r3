# 06: Signals

**What to build:** Each Change carries before → after Signals for cyclomatic complexity, cognitive complexity, function length, nesting depth and parameter count. They are computed from the tree-sitter trees of both sides, counted the way each language's standard tool counts them (research file §1b), and compared with the spec's threshold table. Over-threshold Signals are shown on the Change in the tree and the Theme shows a count. All Signals appear in the code pane header. `?` on a badge explains the metric, the counting tool, the threshold and its source, including that the rule is often off by default in that tool. No aggregate score anywhere.

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] Analysis-seam tables per language and metric, using cases from the reference tools' own test data where possible (gocyclo, gocognit or Sonar examples, funlen, revive, ruff C901, pylint, eslint, sonarjs), with expected values matching those tools.
- [ ] Quirks reproduced and tested: gocyclo counts `&&`/`||` but ruff C901 does not; funlen excludes signature and brace lines while eslint includes them; pylint does not treat `with` as nesting; revive does not count unnamed params.
- [ ] Added symbols show only the after value; deleted symbols show no Signal.
- [ ] Over-threshold means After > Threshold, rendered prominently; the rest are dim and only in the code pane header.
