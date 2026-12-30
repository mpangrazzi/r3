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

## My own rules

They win where they disagree with anything above.

- When a test covers a change, check its assertions would fail on the old or a wrong result: flag non-empty or status-only checks, either-or or conditional assertions, coincidental passes and needless mocking. Ask for an exact expected value or a real round trip.
- When a finding is a bug or an unhandled failure path, ask for a focused regression test along with the fix, and name the exact scenario it must exercise.
- When new code mirrors an existing path (another endpoint, execution mode, later step or sibling implementation), compare them argument by argument and setting by setting. Ask about anything the new path drops, orders differently or configures differently.
- When the change adds logic that repeats a nearby block, such as a sibling function, sync/async twin, second error handler, similar tests or repeated literal, ask to extract one shared helper, fixture or constant.
- When options can conflict or take unsupported values, check what happens if a caller passes them anyway. If one silently wins or a bad value travels downstream, ask to reject it early with a clear error, or document the precedence.
- When optional values are tested by truthiness or skipped when null, trace omitted, explicit null, empty string and zero separately. Ask for presence checks where any of these means something different to the caller.
- For every query, load, buffer or cache the change touches, check what actually bounds its size, scan or lifetime. A limit that is ignored, skipped after overflow or only caps the output is a finding; ask for a real bound or pagination.
- When work can stall, be abandoned or fail during cleanup (downloads, streams, multi-step runs, teardown), check that it stops and the failure shows. Ask for a deadline, cancellation or a reported error instead of silently running on or passing.
- When a function changes a dictionary or object it was handed, including through a shallow copy or a callee that mutates it, ask for a copy or a returned result instead of the hidden side effect.
- Check that docstrings, test comments and setting names added by the change match what the code really does. Point out stale names and promised behaviour that nothing enforces, and ask to correct the text or the code.
- Check type hints on new or changed signatures against what the code really accepts and returns, such as a handled null missing from the type or an untyped pass-through result. Ask for the precise annotation.
- Look for what can be removed: unused options, extra layers, state kept twice, special cases that rarely happen and tests that repeat others. Suggest the simpler version, and say what would be lost.
