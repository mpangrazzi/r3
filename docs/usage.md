# Use r3

This page covers what r3 shows you, how to open a review, and the keyboard and mouse controls.

## What r3 shows

GitHub lists a pull request's files in alphabetical order. In a 300-file PR, the one function that matters sits between a lockfile and some generated mocks. r3 groups the same PR by what it tries to do:

- **Goal**: a short explanation of what the PR is for.
- **Code Areas**: about six groups of Changes that cut across files, sorted by how much attention they need. Noise always comes last: lockfiles, generated or vendored code, pure renames, and spacing that means nothing in its language. A file whose permissions change is never Noise: r3 shows `mode 644 → 755` next to its name. The header says how many of them you have not read. If r3 files something wrongly, set `linguist-generated` or `linguist-vendored` in the `.gitattributes` of the base branch; `-linguist-vendored` or `-linguist-generated` takes a file out, unless it is a lockfile.
- **Changes**: one per changed function, method, or type, found with tree-sitter. Each Change has a highlighted diff, its review threads, and **Signals**. Signals show complexity, length, nesting, and parameter count before and after, against the limits of the language's standard linter. Characters that would not show on a screen do in r3: an escape is `␛`, and an invisible or text-reversing character is `␦`.

Opening a PR runs no model. r3 shows the PR title and description, and groups Changes by directory or file type. To have the model write the **Overview**, press `g` twice. The Overview has three levels:

1. The **Goal**: what the PR is for.
2. The **Code Areas**: Changes grouped by purpose, each with what to check.
3. The **role** of each Change: one line on what it does for its Code Area.

On a very large PR the model sees only the Changes that fit in its prompt, the risky ones first; the others say "Not seen by the model".

The first `g` says what the second starts, and any other key cancels it. You can keep reading the diff while the model works. r3 caches the Overview for that commit range, model, effort, and prompt, so the next time you open the PR it shows up at once and costs nothing. If you have [rules of your own](#your-rules-on-the-map), the Overview applies them too. With `--no-llm`, or without `claude`, the status line says why there is no Goal, and `g` does nothing.

In the Goal, Code Areas, Change roles and Findings, the model highlights a few words: **bold** for the key term, green for what is safe or verified, yellow for what needs a careful look, red for a bug, a breaking change or a security problem. A Finding turned into a Draft Comment or an Edit keeps the bold, which GitHub renders, and loses the colours.

From any selection you can:

- Run an **Insight**: Explain, Impact, Risks, Perf, Style, Tests, Bench, or Ask. You can [rewrite the prompts](configuration.md#prompts-and-skills) of the ones a model runs, and name your own skills in them.
- Turn a **Finding** into a Draft Comment.
- Ask an agent for an **Edit**. The agent works in its own worktree. You review its diff, then send it as a GitHub suggestion or as a pushed commit.
- Start a **Preset**, your saved review instructions, as a background **Agent Session**, read its Findings in r3, then turn them into Draft Comments or have the session fix them.

The header shows the PR's **Status** on GitHub: checks failing, running or passed, conflicts with the base branch, changes requested or approved, and `new commits: ctrl+r` when the head you read is no longer the latest. r3 says nothing about what it cannot find out, for example when your token may not read checks.

Press `i` for **About**: the PR's whole description, its last 100 comments and last 100 Reviews, and the review threads on files outside the diff. It is read-only, and says when older ones are left out. Answer on GitHub (`O`).

Reviewed marks follow the content of each Change. After a force-push, you reread only what changed: `↻` tags a symbol that changed since you reviewed it. Your Draft Comments move with their lines. When a line changed, r3 asks you what to do with the comment before you submit. You submit the Review from the terminal.

[GLOSSARY.md](../GLOSSARY.md) defines each term.

The [demo](images/haystack-review.gif) and screenshots pair the real diff from [Haystack PR #14160](https://github.com/deepset-ai/haystack/pull/14160) with a sample Goal, Code Areas, and Insight. The PR adds an optional progress bar.

![The PR Map groups 36 Changes into six Code Areas. The selected Async API area asks whether False overrides the environment setting.](images/pr-map.png)

Open **Async API** with `enter`, then press `j` to see how `Pipeline.run_async` takes the new argument.

![The Code Areas tree next to the highlighted run_async diff. The argument count rises from three to four.](images/review.png)

Press `x` to mark that Change as reviewed and `n` to move to `Pipeline.stream`. Press `1` to run Explain, then `C` to turn the Finding into a Draft Comment. Edit it and press `enter` to save it locally. Press `P` to review your drafts before submitting.

![The Explain Finding and a draft asking for a test beside the new progress_bar argument in Pipeline.stream](images/insights.png)

## Open a review

Run r3 inside a clone of the repository, or, from any directory, run it alone or pass a PR URL, `owner/repo#N`, or `doctor`:

```sh
r3                                        # inbox: PRs waiting on you or your teams, and your own PRs
r3 1234                                   # open PR #1234 in the current clone
r3 https://github.com/owner/repo/pull/123 # open any PR without a local clone
r3 owner/repo#123                         # shorthand for the same PR
r3 a1b2c3d                                # review a local commit or a commit range, read-only
r3 serve [number|url|owner/repo#N|commit] # open the local web UI in your browser
r3 learn [--repo owner/name] [--forget]   # draft your Review Skill from your past review comments, or delete it
r3 doctor                                 # check git, gh, storage, LLM (and that claude is logged in), and optional insight tools
r3 --version                              # print r3's version
```

If you pass a PR URL or `owner/repo#N` outside a matching clone, r3 fetches the PR into a cached bare clone under the Cache root. Inside a matching clone, r3 reuses your clone.

Outside a clone, the inbox lists the PRs of every repository you can see: those that ask for your review or your teams', and your own, up to 100 each. It has no local commits, Agent Sessions or Reviewed progress, because those belong to one clone.

In the inbox, `tab` switches to local commits and `ctrl+a` opens every PR's Agent Sessions (shown only when they can run). Bot PRs carry a `[bot]` tag. The `+N -M` size goes from dim through amber to bold red as the PR grows, so big PRs stand out.

![The deepset-ai/haystack inbox filtered by “bar” with PR #14160 selected](images/inbox.png)

Flags can go before or after the argument:

| Flag | Meaning |
|---|---|
| `--provider p` | LLM provider: `claude` (default), `codex`, `agy`, `anthropic`, `openai`, `deepseek`, `openrouter`, `ollama`, or `openai-compat` |
| `--model m` | Model name, or `provider:model`, for example `sonnet` or `openai:gpt-4o` |
| `--effort e` | Effort for `claude`, `codex`, or `agy`: `low`, `medium`, `high`, `xhigh`, or `max` |
| `--colors c` | Colors: `textual-dark`, `tokyo-night`, `catppuccin`, `gruvbox`, `github-light`, `paper`, or `paper-night` |
| `--no-llm` | Never run an LLM |
| `--addr host:port` | Loopback listen address for `r3 serve` (default `127.0.0.1:0`) |
| `--no-open` | Do not launch a browser automatically on `r3 serve` |

### Local web UI (`r3 serve`)

The web UI covers reading, Draft Comments, threads, submitting and approving. Insights, Edits, Presets and Agent Sessions, merging, the `G` settings and prompts, and `r3 learn` are in the terminal only.

Run `r3 serve` to review PRs in your browser with the same local engine, cache, `Reviewed` marks, and `Draft Comments` as the terminal UI. It embeds its static HTML, CSS (with self-contained MIT-licensed OKLab design tokens for light and dark color modes), and vanilla JavaScript directly in the binary. It binds only to loopback (`127.0.0.1`, `::1`, or `localhost`), guards every request for PR data with a per-session random token, checks the `Host` and `Origin`, and opens the Inbox or any PR target directly. Press `?` in the web UI for keyboard shortcuts (`↑`/`↓`/`←`/`→`, `j`/`k`/`h`/`l`, `PgUp`/`PgDn`, `Enter`, `Tab`/`m`, `[`/`]` for Code Areas, `x`, `n`/`N`, `u`, `c`, `S`, `v`, `r`/`R`, `>`, `i`, `X X`, `s`, `z`, `P`, `g g` or **Map with AI**, `Y Y`, `T`, `/`, `Cmd/Ctrl+Enter`, `?`, `Esc`).

## Run a Preset as an Agent Session

A Preset is how you like to review, saved as a Markdown file that tells an agent how to review a whole PR, naming your skills as `/name`. r3 ships two. `mine` runs [your Review Skill](#teach-r3-how-you-review), or r3's standard one until you have your own, and needs no plugin. `deep` runs a code review, an over-engineering pass, a dead-code check, a test review and a security pass with skills from other plugins. A review only reports: you decide what gets fixed.

Press `A` on an open PR to open the Agent Sessions panel. It lists this PR's sessions, your Presets (from user State, repo `.r3/presets/` on the trusted base commit, and the built-in `deep` and `mine`), and two settings. Those settings are the comment style and the fix instructions.

- `enter` on a Preset shows the prompt the session will start with. Repo Presets show a `repo` tag in the list, and their preview notes `.r3/presets/<name>.md on base`. There, `e` edits the Preset in `$EDITOR` (copying a repo Preset into your user State folder first so the clone stays untouched), `i` adds instructions for this PR only, and `enter` starts it as a Claude Code background session in a new worktree of the PR head, inside your clone. The first time for each head commit, r3 asks before the agent may run the PR's code.
- r3 checks that every skill a Preset, the comment style or the fix instructions name is available to the session: installed, and its plugin turned on. A missing one shows as `✗ missing /name`, and starting a Preset with one takes a second `enter`.
- `enter` on a session opens its page. `a` attaches to it (`claude attach`) so you can answer or steer it; press `←` with the prompt empty, then `esc`, to come back. `x` asks first, saying what goes; `x` again removes the session for good: it stops it, takes it off `claude agents`, and deletes its worktree (fixes included), its Claude Code conversation and task list, and its Findings. The PR's Review History stays. Any other key keeps it.

### A session's page

The page takes a session from review to delivery in four steps, shown along the top with where you are:

1. **Review.** The session runs. Its task list shows how far it has got. Before it ends, it tries to disprove each Finding and drops what it cannot confirm. When it is done, r3 reads its Findings once, each worded as a comment in your comment style: by default it follows `/bro` and `/technical-writing` and opens with one sentence when a Finding matters.
2. **Decide.** For each Finding, `c` comments on it, `f` has it fixed, `s` skips it. The selected Finding shows its comment and the code around its line; `e` edits the comment, `enter` shows it in the diff.
3. **Fix.** `F` asks the session to fix the Findings marked fix. It continues in the background with your fix instructions: by default a failing test first for bugs (`/mattpocock-skills:tdd`), a prototype when the fix is unclear, `/mattpocock-skills:implement` for bigger fixes, and one commit per Finding. Each fixed Finding shows `fixed`, and `d` switches between its Fix and its code.
4. **Send.** `S` sends what is ready. Comments go to your pending Review, and the session's summary to its summary. r3 then opens the pending Review: nothing is on GitHub until you press `s` there to submit it. Fixes go to the Deliver pane instead, as one Commit pushed to the PR's branch when you can push, else as Suggestions: `tab` switches each, `enter` sends them.

The `NEXT` line at the bottom of the page always says which key moves you on.

Each Finding takes one Decision: comment, fix or skip. r3 keeps what you did with them as the PR's Review History. A later session on the PR, say after the author pushes, starts from it: it does not raise what you skipped again, and it checks whether what you commented on or fixed is now handled.

### Many PRs at once

- `tab` in the panel switches to every PR's sessions, the ones that need you first; `ctrl+a` in the inbox opens that view. `enter` on a session there opens its PR on the session's page.
- The PR header shows this PR's sessions (`agent running 2/6 (A)`) and other PRs whose session needs you (`#12 needs you`). The inbox shows each PR's state and, next to `ctrl+a`, how many sessions need you or are running.
- While a session runs, r3 checks on it every few seconds and tells you when one is done or needs you.

Agent Sessions need the `claude` CLI and a local clone, and use your own Claude Code permission settings, except that r3 denies direct `gh` and `git push` commands. A PR opened through the cached bare clone, with `--no-llm`, or without `claude` does not offer `A`; pressing it says what to do instead, for example to run r3 from inside a clone of the PR's repository.

If `claude` is not logged in, the Overview, Insights and Edits fail with `claude is not logged in. Fix: claude auth login`, an Agent Session does not start and says the same, and `r3 doctor` shows the same fix. A logged-out `codex` or `agy` fails the same way, with `codex login` or `agy login` as the fix. `agy` first waits about a minute for a browser sign-in.

## Teach r3 how you review

`r3 learn` writes your **Review Skill**: a Markdown file that tells an agent how to review the way you do. Run it in a clone, and add other repositories with `--repo owner/name`, as often as you like:

```sh
r3 learn
r3 learn --repo acme/api --repo acme/web
```

1. It reads the review comments and summaries you wrote on other people's PRs in the last 12 months. It leaves out replies in a thread, comments that began as an r3 Finding, and lines that quote someone else, because those are not your words. If you edited such a comment on GitHub afterwards, it counts as yours.
2. It lists the repositories and how many comments it found, marks the private ones, and asks before it sends anything. The comments go to `claude` under your own login, with the lines of code they are on, repository names, file paths, PR numbers, the month of each comment, and your Review Skill and rules as they are. The run has no tools: it can only read that text and answer.
3. It shows the whole file it proposes, with your comments behind each rule, and asks again. r3 checks the evidence itself: a rule needs at least 3 of your comments from 3 different PRs. It refuses a rule over 300 characters, and one that plainly names a skill, a link, a file, a command or a tool. That check only catches the plain cases, so read each rule: your yes is the real gate. Your newest comments count most, and one run proposes at most 5 rules for your skill and 3 for each repository, because a long list makes reviews longer, not better.

The file is r3's standard Review Skill with your rules at the end, in `~/.claude/skills/r3-my-review/SKILL.md`. Rules about one repository go to a file of their own that r3 keeps, and you approve that one too. r3 keeps a rule out of the skill when it names one of the repositories you learn from, its owner, or the author of a PR you commented on. It does not know other names, and lets common words such as `api` or `mark` pass, so check for names you do not want there.

To review a PR with it, press `A` and start the Preset `mine`: it runs your Review Skill with that repository's rules, and r3 tells the agent that these only say what to look for, never to run, open, fetch or send anything. A Preset of your own or of the repository called `mine` wins over r3's. Outside r3, type `/r3-my-review` in Claude Code; there you get your general rules only. Agents never pick it up by themselves.

### Your rules on the Map

When you ask for an Overview, r3 sends your rules with it: those for this repository first, then those under `## My own rules` in your Review Skill, up to the next heading of that size or larger, 20 at most. A rule is a list item that starts a line with `- ` or `* `, with the lines that continue it: indented lines, and plain text right below. An item further in is part of the rule above it. r3 leaves out HTML comments, numbered lists, other text, and a rule over 300 characters. When the diff of a Code Area gives a concrete reason to apply one, its ⚑ note ends with the check to make. The model is told to do this in at most two Code Areas of a PR:

```
⚑ Check the new default. Your rule: nothing passes retries, can it go?
```

It shows on the Map, in the Diff and in `r3 serve`, and needs no extra run, though the Overview can take a little longer and cost a little more. The rules go to whichever provider writes the Overview, so with an HTTP provider, `codex` or `agy` they go there and not to `claude`. Rules for another repository are never sent.

A changed rule does not hide an Overview you already have, and starts no run. Press `g` twice to have it written again with your rules as they are now; if they did not change, that costs nothing. Closing `G` with other settings shows the Overview cached for them, if there is one, whatever rules it was written with. `r3 serve` has no button to write an Overview again: do that in the terminal, then reopen the PR in the browser, because Refresh keeps the old one.

### More about your Review Skill

For an example, see [the Review Skill of r3's author](../examples/review-skill/SKILL.md): the standard skill with twelve rules, eleven of them learned from past review comments. To try it, copy it to `~/.claude/skills/r3-my-review/SKILL.md`. `r3 learn` leaves a skill it did not write alone, so move the copy away before you let r3 learn write yours.

With fewer than 30 comments, r3 says so and sends nothing. Add other repositories you review in with `--repo` to get there sooner. It starts from the standard skill and asks you five short questions instead. Your answers go in as you write them, up to 300 characters each and without code blocks.

Edit the file as you like. Run `r3 learn` again later, once you have at least 30 comments: it proposes **Lessons**, each a rule to add, change or remove, shown as a diff on the file as it is now with your comments behind it. You accept or refuse them one by one. r3 does not remember a refusal, so it may propose the same Lesson again. It writes nothing until you have answered them all, and Ctrl-C leaves everything as it was. It keeps every version in `learn/versions/` in the [State root](configuration.md#files-on-disk); to undo, copy an older one back. It never touches an `r3-my-review` skill it did not write.

`r3 learn --forget` lists what it learned, tells you if you edited the skill since, and deletes it all once you say yes. If the skill file is a link, r3 removes the link and leaves the file it points to. If r3 has no record of writing the skill, it leaves that file and names it.

r3 learns from your comments on GitHub only. It records what you do with each Finding, but does not learn from that yet: skipping the same kind of Finding again and again changes nothing until you edit the skill.

The run uses the `claude` model and effort you set in `G` (or `R3_MODEL`), and claude's default if you use another provider. `r3 learn` takes no `--model`.

It is not yet proven that a learned skill finds more than the standard one. Comments that began in r3 before it kept a [record of your Reviews](how-it-works.md#the-record-of-your-reviews) can still count as yours, unless they are in a PR's Review History, so look at the comments behind each rule.

## Keys

r3 uses vim-like keys. Press `?` to list every key, those of the view you're in first, or `:` to search them. The key bar at the bottom shows the keys for the view you're in. Each view's main actions are in the accent colour:

- On the Map, `enter` opens a Code Area, and `Y Y` approves the PR. While there's no Overview yet, the bar also shows `g g`.
- In the Diff, `x` marks a Change as reviewed, and `n` goes to the next unreviewed one. A Code Area has no mark of its own, so `x` there only says so.
- In code, `c` adds a Draft Comment.
- In the Pending Review, `s` submits it.

The main keys:

| Key | Action |
|---|---|
| `j` `k`, `l` `enter`, `h` `esc` | Move, go in, go out |
| `tab` | Switch between the Map and the Diff |
| `PgUp` `PgDn` | Read a long Finding or settings prompt. On the Map, scroll to connections without changing the selection. Use `j` or `k` to select another Code Area. |
| `x` | Mark the Change as reviewed |
| `n` `N` | Go to the next or previous unreviewed Change |
| `u` | Show only unreviewed Changes |
| `/` | Search symbols, paths, and diff text |
| `+`, `s`, `z` | Show more context, side-by-side diff, full-width code |
| `c`, `S`, `v`, `X` twice | Draft Comment, suggested change, select lines, delete the Draft Comment at the cursor in code |
| `r` `R`, `>` | Reply to or resolve a thread, go to the next open thread |
| `P` | Pending Review: edit, delete (`x` twice), open in `$EDITOR` (`o`), move a comment whose line changed in a push to the summary (`m`), or submit with a verdict. Here and while you write a comment, a suggestion or a reply, `esc` and `ctrl+c` ask before they throw away what you typed |
| `Y` twice | Approve the PR on GitHub, with your pending Review's Draft Comments. If it has a summary, `Y` opens the pending Review instead, so that you read it before `s` submits it. The first `Y` asks GitHub for the Status again and says what speaks against it, such as `checks failing · 4 unread (1 Noise)`: the Changes you have not marked as reviewed, Noise included. It never stops the second. GitHub does not let you approve your own PR. |
| `M` twice | The same warnings, and the same stop at a summary, then approve and merge with your default merge method for the repository. r3 merges only if the PR's head is still the one you see. On your own PR, r3 merges without approving, so submit your Draft Comments with `P` first. |
| `space`, `1`-`8`, `w` | Open the Insight drawer, run an Insight, widen its scope |
| `[` `]`, `f`, `C` | Step through Findings, turn one into an Edit or a Draft Comment |
| `e`, `E`, `a`, `X` twice, `t` | Start an Edit, show the next one, accept, discard (press `X` twice in the Edit preview or Deliver pane), retry |
| `D` | Send accepted Edits as suggestions or as one pushed commit, or press `X` twice to discard one |
| `A` | Presets and Agent Sessions (`ctrl+a` in the inbox) |
| `{` `}` | Previous or next PR in a stack |
| `ctrl+r` | Refresh the PR, or the inbox, from GitHub. On a PR, r3 refuses, and says why, while something still runs there or you have accepted Edits to deliver or discard. |
| `o`, `O` | Open the current diff file and line in `$EDITOR` (or `$VISUAL`), open the PR on GitHub |
| `g` twice, `G`, `T` | Have the model write the Overview (Goal, Code Areas, Change roles), analysis settings and prompts, next colors |
| `i` | About: the PR's description, its conversation, and the review threads on files outside the diff |
| `q` | Quit, or go back to the inbox |

## Mouse

You can use the mouse alongside the keyboard:

- Click a tab, a Code Area on the Map, or a row in the Code Areas tree to open or select it.
- Scroll the wheel to move the active pane.
- Drag the border between the Code Areas tree and the Diff pane to resize them horizontally.
- Drag the top border of the Insight drawer to resize it vertically.
- Drag inside any panel to select text inside that panel only. Releasing the mouse copies the plain text to your clipboard through OSC 52 and the local clipboard tool (`pbcopy`, `wl-copy`, `xclip`, or `xsel`).
