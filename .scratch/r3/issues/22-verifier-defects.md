# 22: Fix defects found by the real-PR verifier (cli/cli #14035)

**What to build:** Fix the defects a read-only verifier found running r3 on cli/cli #14035 (314 files, 1,133 Changes, 9 threads). The frames are in the scratchpad `verify/` directory of the 2026-12-12 session.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] Side-by-side (`s`) drops inline threads and drafts. They must render in both views (story 62).
- [ ] Theme rows truncate their reviewed count, risk marker and over count when titles are long. Truncate the title, never the counts (stories 8 and 25).
- [ ] On a big PR the Overview put 962 of 1,133 Changes in "Other" with no notice. Show the digest's "truncated" notice in the UI, and make the prompt or the post-processing keep "Other" small, e.g. by assigning unplaced Changes to the Theme of their directory siblings (story 35).
- [ ] The `u` filter is invisible: show it in the header and status line.
- [ ] A kept search leaves its status text over the comment prompt. The prompt's hint wins while composing.
- [ ] `?` help and the spec's Keys contract omit `c`, `v`, `space`, `e`, `r`/`R`, `x`, `n/N`, `u`, `P`, `+`, `d`. Every key must be in the key table and the spec.
- [ ] Noise overview repeats a lockfile once per hunk: list one row per file.
- [ ] `dependabot.yml` is classed as Noise. Config files are not Noise.
