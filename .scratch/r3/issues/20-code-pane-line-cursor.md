# 20: A line cursor in the code pane

**What to build:** The code pane gets a visible line cursor that `j/k` move when the pane is focused, scrolling only to keep the cursor on screen. Every line-scoped action uses the cursor instead of the top visible row: `c` (comment), `v` (start a range), `r`/`R` (reply to or resolve the thread under the cursor), `o` (open in `$EDITOR`), and later `e` (Edit) and Finding jumps. The selected thread or draft is highlighted. Found while landing 13 and 14: both used "the top visible row" because no cursor existed.

**Blocked by:** 14, 19

**Status:** ready-for-agent

- [ ] App-seam test: moving the cursor 5 lines down and pressing `c` creates a Draft Comment on that line, not the top row.
- [ ] A range made with `v` plus `j/k` starts and ends exactly at the cursor positions.
- [ ] `r` on a line inside a thread block replies to that thread; the targeted thread is visibly marked.
- [ ] The cursor survives an Overview overlay or a thread refetch on the same Change (it stays on the same diff line).
