# Suggestion placement spike (2026-12-13)

Ticket 03. Question: what does the review API accept for a ```` ```suggestion ```` comment in a **pending** review? Tested live against a private scratch repo, `mpangrazzi/r3-suggestion-spike` (https://github.com/mpangrazzi/r3-suggestion-spike), PR #1. The repo is not deleted. The token lacks `delete_repo`, so the user deletes it.

## Setup

`f.txt` has 60 lines (`line 1` .. `line 60`) on `main`. Branch `feat` rewrites lines 10, 12, 40 and 42 to `line N CHANGED`. The diff has two hunks: `@@ -7,9 +7,9 @@` (new lines 7-15) and `@@ -37,9 +37,9 @@` (new lines 37-45). Line 25 is outside both. Head SHA `102322a53c00565c4d9691ac9ebfc96f60ffba96`.

## Results

Every case: `POST /repos/mpangrazzi/r3-suggestion-spike/pulls/1/reviews` with `commit_id` and one entry in `comments[]` (`path: f.txt`, body a suggestion block, no `event`, so PENDING). Each created review was then deleted with `DELETE .../reviews/{id}` (HTTP 200) before the next case.

| # | Case | Comment fields | Status | Error message |
|---|---|---|---|---|
| 1 | RIGHT, added line in hunk 1 | `line:10, side:RIGHT` | 200 | none |
| 2 | RIGHT, context line in hunk 1 | `line:11, side:RIGHT` | 200 | none |
| 3 | RIGHT, line outside any hunk | `line:25, side:RIGHT` | 422 | `{"message":"Unprocessable Entity","errors":["Line could not be resolved"],"documentation_url":"https://docs.github.com/rest/pulls/reviews#create-a-review-for-a-pull-request","status":"422"}` |
| 4 | Range inside hunk 1 | `start_line:9, start_side:RIGHT, line:11, side:RIGHT` | 200 | none |
| 5 | Range from hunk 1 to hunk 2 | `start_line:11, start_side:RIGHT, line:40, side:RIGHT` | 200 | none (comment stored, `position` 17) |
| 6 | LEFT, deleted line | `line:10, side:LEFT` | 200 | none |
| 7 | Empty suggestion (deletes the line) | `line:10, side:RIGHT`, body ```` ```suggestion\n``` ```` | 200 | none |

Extra probes, same shape:

| # | Case | Comment fields | Status | Error message |
|---|---|---|---|---|
| 8 | Range, start in hunk 1, end outside | `start_line:14, line:20, RIGHT` | 422 | `Line could not be resolved` (same body as case 3) |
| 9 | Range wholly outside hunks | `start_line:20, line:30, RIGHT` | 422 | `Line could not be resolved` |
| 10 | Line past end of file | `line:99, RIGHT` | 422 | `Line could not be resolved` |
| 11 | LEFT, context line | `line:11, side:LEFT` | 200 | none |
| 12 | Range LEFT start to RIGHT end | `start_line:10, start_side:LEFT, line:11, side:RIGHT` | 200 | none |

Full flow, once: create a pending review with two comments (case 1 as a suggestion, plus a plain range comment `start_line:40, line:42, RIGHT`) and no `event`. Response 200, `state: PENDING`. Then `POST .../reviews/{id}/events` with `event=COMMENT` and `body`. Response 200, `state: COMMENTED`, body kept. Both comments were attached. This review is the only one submitted, on the scratch PR.

Observations:
- While the review is PENDING, `GET .../reviews/{id}/comments` returns `position` and null `line`, `start_line` and `side`. r3 must not read those fields back to re-display a pending Draft Comment. It should keep its own copy.
- The API checks only that each endpoint resolves to a line in the PR diff for that side. It does not look at the suggestion body, and it does not reject a LEFT suggestion or an empty one.
- **Not verified:** whether a LEFT suggestion, or a range that spans hunks, can be applied by the author with "Commit suggestion". Acceptance by the create-review endpoint is not the same as being applicable.

## Commands

```sh
R=repos/mpangrazzi/r3-suggestion-spike/pulls/1
SHA=102322a53c00565c4d9691ac9ebfc96f60ffba96
# setup
gh repo create mpangrazzi/r3-suggestion-spike --private --source . --push
gh pr create -R mpangrazzi/r3-suggestion-spike -B main -H feat -t spike -b spike
# one case (fields vary per row), then delete the pending review
req=$(jq -nc --arg sha $SHA --arg b $'```suggestion\nreplaced\n```' --argjson f '{"line":10,"side":"RIGHT"}' \
  '{commit_id:$sha,comments:[({path:"f.txt",body:$b}+$f)]}')
echo "$req" | gh api -X POST $R/reviews --input - --include
gh api -X DELETE $R/reviews/$ID --include
# full flow
gh api -X POST $R/reviews --input - --include        # two comments, no event
gh api -X POST $R/reviews/$ID/events -f event=COMMENT -f body="r3 spike: overall note" --include
```

## Eligibility rule for r3

Evidence: the API rejects (422 `Line could not be resolved`) any comment where `line`, or `start_line` for a range, is not a line of the PR diff on the stated side. It accepts a range whose two ends are in different hunks (case 5), and it accepts LEFT-side and empty suggestions.

A finding's Edit is delivered as a Suggestion only when all of these hold:

1. The Edit touches one file.
2. It replaces one contiguous block of lines on the RIGHT side (`side: RIGHT`, and `start_side: RIGHT` for a range). A single line sets `line` only. A range sets `start_line` and `line`.
3. Every line of the block is a line of the PR diff on the RIGHT side (added or context), and the whole block lies inside a **single hunk**.

Otherwise the Edit is delivered as a Commit only.

Condition 3 is stricter than the API. The API would accept a range across two hunks (case 5), but that range would replace the untouched lines between the hunks, which the Reviewer never saw. Applying it is unverified, so r3 does not offer it. A deletion Edit (empty replacement) is eligible under the same rules, since case 7 was accepted. LEFT-side Suggestions are ineligible: accepted by the API (cases 6, 11, 12) but not applicable by the author, and unverified.
