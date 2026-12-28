# r3 learns how you review, but never submits a Review alone

r3 can write a Review Skill from the Reviewer's own past comments and keep improving it. The aim is that r3 does more of each review over time. We considered the obvious end point, r3 approving simple PRs by itself, and rejected it: an approval carries the Reviewer's name, r3 has no record yet that shows its judgement matches theirs, and a PR's text is untrusted input to the model that would judge it. So the Reviewer always presses the last key, and nothing learned can change that.

- **What is learned is a file.** The Review Skill is plain Markdown in the Reviewer's own skills folder. They can read it, edit it, undo it and use it without r3. We rejected a hidden profile or a trained model, because nobody can check or correct one.
- **Nothing changes without a yes.** The first draft, and each later Lesson, is shown with the comments behind it, and only what the Reviewer accepts is written. A rule needs at least three of their comments from three different PRs. r3 counts them itself and does not trust the model's count.
- **r3 does not learn from itself.** A comment that began as an r3 Finding is not the Reviewer's own words. r3 records what it proposed and what became of it, and leaves those comments out. Without this, the skill would drift towards whatever r3 already says.
- **"Not looked at" is not "skipped".** A Finding the Reviewer never opened says nothing about their taste, so it is recorded as its own state.
- **Learning runs have no tools.** The comments, and the code they are on, are untrusted input, and the output becomes instructions for later runs. So the model gets text and returns text, and a Lesson that names a skill, a command or a tool is refused.
