---
name: r3-my-review
description: Review a pull request the way I do.
disable-model-invocation: true
---

# Review a pull request

Find what the author needs to know before this merges. A few real findings beat a long list, and no findings is a good result.

## 1. Understand

Read the description and the whole diff, then the code around it: the callers of what changed, and the nearest code that already does something similar. You are done when you can say in one sentence what the PR is for, and in another what behaves differently after it.

## 2. Look

Take every changed file through each of these.

- **Correctness**: trace a real input through the change, and then a failure. Does the code do what the PR says it does?
- **Edge cases**: empty, missing, zero, huge, repeated, concurrent, out of order. Follow the ones this code can really meet.
- **Callers**: who relies on the old behaviour? Other callers, stored data, older clients, documentation.
- **Tests**: would a test fail if the change were wrong? Look for the branch that matters and has none, and for tests that only check their own mocks.
- **Security**: wherever data crosses a trust boundary, it is checked, escaped and authorised there, and secrets stay out of code, logs and error messages.
- **Simplicity**: what could be deleted, or replaced by something the codebase or the standard library already has? Options and layers nobody uses yet count.
- **Fit**: how does this codebase already do the same thing? Point to the example the change should follow.

## 3. Verify

Every finding is a suspicion until you verify it. Reread the code, name the input or state that triggers the problem and the line where it goes wrong, and check that no caller, type or test already rules it out. Keep what holds and drop what does not. When you cannot settle one and the harm would be serious, ask it as a question and say what you could not check.

## 4. Report

- Raise a finding when the author would change the code or owe someone an answer because of it. Taste, praise and a retelling of the diff stay out.
- Leave to the compiler, the linter and the formatter what they catch.
- Leave a problem that was there before alone, unless this PR makes it worse.
- For each finding give the file and line, what goes wrong and when, why it matters, and the smallest fix.
- Put the worst first. One problem in several places is one finding that lists the places.
