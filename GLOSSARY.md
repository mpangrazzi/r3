# r3 glossary

A fast terminal tool for reviewing GitHub pull requests by intent rather than by file, with agent-assisted insights and edits.

## Reading a PR

**Goal**:
The one-sentence statement of what a PR is trying to achieve; the top level of navigation.
_Avoid_: Summary, description (the PR description is the author's text, the Goal is ours)

**Theme**:
A cross-file group of Changes that serve one purpose; a PR has about six. Every Change belongs to exactly one Theme.
_Avoid_: Part, section, group, cluster

**Change**:
One modified symbol (function, method, type) or, where no symbol encloses the edit, one diff hunk. The unit the Reviewer reads and marks.
_Avoid_: Hunk (a Change is often but not always a hunk), diff

**Noise**:
The Theme of Changes that need no human reading: generated files, lockfiles, vendored code, pure renames, whitespace-only changes. Always listed last.
_Avoid_: Boilerplate, junk

**Map**:
The tab that shows the PR's Themes and how they connect (calls, references, tests between their Changes); the other tab is the Diff.
_Avoid_: Graph

**Reviewed**:
A mark the Reviewer puts on a Change, tied to its content: it disappears if the Author changes that content.
_Avoid_: Viewed, seen, done

**Overview**:
The LLM job that writes the Goal and the Themes for a PR head, cached per head SHA.

## Acting on a PR

**Insight**:
An on-demand analysis of the current selection that produces findings the Reviewer can act on.
_Avoid_: Check, action, analysis

**Finding**:
One actionable item an Insight produced, anchored to code; it can become a Draft Comment or an Edit.

**Signal**:
A measured fact about a Change, shown as a before → after value against a per-language threshold (e.g. cyclomatic complexity 8 → 14, threshold 15). Never combined into a score.
_Avoid_: Score, perf score, rating

**Style Finding**:
A Finding about a changed line that breaks the repository's own conventions.
_Avoid_: Code style (ambiguous with syntax highlighting), lint error

**Edit**:
An agent-assisted change to the PR's code, made locally first and then delivered as a Suggestion or a Commit.
_Avoid_: Fix, patch

**Suggestion**:
An Edit delivered as a GitHub suggestion comment, for the PR author to accept.

**Commit**:
Accepted Edits delivered as one commit pushed to the PR branch, never force-pushed; only offered when the Reviewer can push there.

**Draft Comment**:
A line comment held locally until the Review is submitted.

**Review**:
The batch of Draft Comments and Suggestions submitted to GitHub at once, with a verdict (approve, request changes, comment).
_Avoid_: Feedback

## People

**Reviewer**:
The user of this tool, reading someone else's PR.

**Author**:
The person who opened the PR.
