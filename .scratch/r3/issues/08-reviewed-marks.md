# 08: Reviewed marks and re-review

**What to build:** `x` marks the current Change as Reviewed. Marks are stored in the State root keyed by Change ID (content hash, ADR 0005), never in the Cache root. `n`/`N` jump to the next or previous unreviewed Change, skipping Noise. The header and each Theme show progress. After the Author pushes or force-pushes, Changes whose content is unchanged stay Reviewed and changed ones become unreviewed. A "new since my last review" filter (toggled from the palette and with a key) hides everything that is still Reviewed.

**Blocked by:** 04

**Status:** ready-for-agent

- [ ] App-seam test: mark 3 Changes, force-push a head that moves one of them and edits another → exactly 2 remain Reviewed.
- [ ] Marks survive restarting r3 and clearing the Cache root.
- [ ] `n` from the last unreviewed Change wraps around; with everything Reviewed it shows "all reviewed".
- [ ] The filter view lists only unreviewed Changes, and Themes left empty are hidden.
