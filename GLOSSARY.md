# r3 glossary

A fast terminal tool for reviewing GitHub pull requests by intent rather than by file, with agent-assisted insights and edits.

## Reading a PR

**Goal**:
The one-sentence statement of what a PR is trying to achieve; the top level of navigation.
_Avoid_: Summary, description (the PR description is the author's text, the Goal is ours)

**Code Area**:
A cross-file group of Changes that serve one purpose; a PR has about six. Every Change belongs to exactly one Code Area. The code calls it a Theme (`analysis.Theme`); the UI never does, so it can't be confused with the colors.
_Avoid_: Theme (in UI text and docs), part, section, group, cluster

**Change**:
One modified symbol (function, method, type) or, where no symbol encloses the edit, one diff hunk. The unit the Reviewer reads and marks.
_Avoid_: Hunk (a Change is often but not always a hunk), diff

**Noise**:
The Code Area of Changes that need no human reading: generated files, lockfiles, vendored code, pure renames, whitespace-only changes where whitespace means nothing. When in doubt a Change is not Noise. Always listed last.
_Avoid_: Boilerplate, junk

**Map**:
The tab that shows the PR's Code Areas and how they connect (calls, references, tests between their Changes); the other tab is the Diff.
_Avoid_: Graph

**Reviewed**:
A mark the Reviewer puts on a Change, tied to its content: it disappears if the Author changes that content.
_Avoid_: Viewed, seen, done

**Overview**:
The LLM job that analyses a PR in three levels: the Goal of the PR, its Code Areas, and the role of each Change in its Code Area. It runs when the Reviewer presses `g` twice, and is cached per head SHA. In `r3 serve` the button that runs it reads "Map with AI"; status and error text still say Overview.
_Avoid_: AI Map

**Watch for**:
The note under a Code Area saying what the Reviewer should check there, marked ⚑. The Overview writes it; without one, r3 derives it from the Code Area's risks and Signals. It may end with "Your rule:" and a check that comes from one of the Reviewer's own rules. The code calls it `Why` (`analysis.Theme.Why`).
_Avoid_: Why (in UI text), risk note

**Status**:
What GitHub says about the PR at the moment r3 asks: its checks, conflicts with the base branch, and review decision. It is never saved, and what GitHub does not say r3 does not mention.
_Avoid_: CI (checks are only a part of it), state

**About**:
The read-only view of what the diff has no place for: the PR's whole description, its conversation (comments on the PR and Review summaries), and the review threads on files outside the diff.
_Avoid_: details, info, discussion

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
_Avoid_: Patch, and Fix for an Edit the Reviewer asked for directly

**Suggestion**:
An Edit delivered as a GitHub suggestion comment, for the PR author to accept.

**Commit**:
Accepted Edits delivered as one commit pushed to the PR branch, never force-pushed; only offered when the Reviewer can push there.

**Draft Comment**:
A line comment held locally until the Review is submitted. It moves with its line when the Author pushes, and is lost when that line changed or left the diff: the Reviewer then moves it to the Review's summary or deletes it.

**Preset**:
A named, saved set of review instructions that an Agent Session runs on a whole PR. It can name the Reviewer's skills as `/name`.
_Avoid_: Template, recipe, workflow

**Agent Session**:
A Claude Code background session (`claude --bg`) that runs a Preset on one PR, in a worktree of its own. Claude Code lists it (`claude agents`) and opens it (`claude attach`); r3 starts it, shows its Findings on the session's page, resumes it to fix the ones the Reviewer marks fix, and sends the rest on as Draft Comments.
_Avoid_: Job, task, run (those are r3's own one-shot agent calls)

**Comment Style**:
The Reviewer's instructions for how an Agent Session's Findings are worded, ready to be Draft Comments; by default plain and human, with no severity labels.
_Avoid_: Tone, voice, template

**Decision**:
What the Reviewer makes of one Agent Session Finding: comment, fix or skip. A Finding has one Decision at a time.
_Avoid_: Verdict (that is the Review's), status, triage

**Fix**:
The commit an Agent Session makes for one Finding the Reviewer decided to fix; sent on, it becomes an Edit.
_Avoid_: Patch, correction

**Review History**:
What the Reviewer did with the Findings of a PR's earlier Agent Sessions: each commented on, fixed or skipped. A later Agent Session on the PR starts from it, and it outlives the sessions it came from.
_Avoid_: Log, memory, past findings

**Fix Instructions**:
The Reviewer's instructions for how an Agent Session fixes the Findings they pick: by default test-first for bugs, a prototype when the fix is unclear, one commit per fix.

**Review Skill**:
The Reviewer's own way of reviewing, as a skill file r3 drafts from their past comments, or their answers, and they approve. Until they have one, the standard Review Skill r3 ships stands in.
_Avoid_: Profile, model, persona

**Lesson**:
One proposed change to the Review Skill, shown with the Reviewer's comments behind it. It changes nothing until they accept it.
_Avoid_: Suggestion (that is a GitHub suggestion), tip, insight

**Review**:
The batch of Draft Comments and Suggestions submitted to GitHub at once, with a verdict (approve, request changes, comment).
_Avoid_: Feedback

## People

**Reviewer**:
The user of this tool, reading someone else's PR.

**Author**:
The person who opened the PR.
