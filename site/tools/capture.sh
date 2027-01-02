#!/usr/bin/env bash
# Recapture the terminal frames on the site from a real r3, then pour them into index.html.
#
#   site/tools/capture.sh capture OUT   # run r3 in a private tmux server, write OUT/*.ansi
#   site/tools/capture.sh fill OUT      # convert OUT/*.ansi into site/index.html
#
# capture needs: R3 (an r3 binary), CLONE (a clone of mpangrazzi/r3 with origin on github.com)
# and DEMO_HOME (a throwaway HOME, so your own r3 state is untouched). No login, no model.
# The AI frames expect an Overview of 0fff41f already cached in DEMO_HOME (open `r3 0fff41f`
# there once and press g g yourself). The "before" frames move that cache aside for a moment;
# claude is a sleeping stand-in, so the "running" frame shows r3's real spinner.
# Each frame is captured in paper and in paper-night: the page shows the one for its scheme.
# learn.ansi is not captured here: it is a second r3 learn run, at 120 columns, against stand-ins
# for gh and claude that print made-up comments and a made-up rule, with the HOME in its path
# rewritten to /Users/rita.
set -euo pipefail
cmd=${1:?capture or fill}; OUT=${2:?output dir}
here=$(cd "$(dirname "$0")" && pwd)

if [ "$cmd" = fill ]; then
  fill() { python3 "$here/ansi2html.py" "$OUT/$1.ansi" --into "$here/../index.html" --name "$2" "${@:3}"; }
  both() { fill "paper/$1" "$2" --fg '#131d1f' --bg '#ece3bd' --night "$OUT/paper-night/$1.ansi" "${@:3}"; }
  for s in wide narrow; do
    for f in before g running done; do both $s-$f hero-$s-$f; done
    fill $s-textual-dark hero-$s-textual-dark
    fill $s-tokyo-night hero-$s-tokyo-night --fg '#c0caf5' --bg '#1a1b26'
    fill $s-catppuccin hero-$s-catppuccin --fg '#cdd6f4' --bg '#1e1e2e'
    fill $s-gruvbox hero-$s-gruvbox --fg '#ebdbb2' --bg '#282828'
    fill $s-github-light hero-$s-github-light --fg '#0f172a' --bg '#ffffff'
  done
  # The Goal section shows only the Goal rows of the before and after captures.
  both wide-before goal-before --lines 3:7; both wide-done goal-after --lines 3:7
  both codearea codearea; both diff diff; both prompts prompts
  fill learn learn --lines 11:26
  exit
fi

: "${R3:?} ${CLONE:?} ${DEMO_HOME:?}"
mkdir -p "$OUT/paper" "$OUT/paper-night" "$OUT/aside" "$DEMO_HOME/bin"
cp "$R3" "$DEMO_HOME/bin/r3"
printf '#!/bin/sh\nexec sleep 301\n' > "$DEMO_HOME/bin/claude"; chmod +x "$DEMO_HOME/bin/claude"
ov="$DEMO_HOME/Library/Caches/r3/overview/mpangrazzi/r3"   # macOS Cache root; ~/.cache/r3 on Linux

t() { tmux -L r3site "$@"; }
keys() { for k in "$@"; do t send-keys -t demo -- "$k"; sleep 0.4; done; }
cap() { sleep "${2:-0.8}"; t capture-pane -e -N -p -t demo > "$OUT/$1.ansi"; }
# TERM must not start with tmux/screen, or r3 falls back to 256 colors.
run() { t send-keys -t demo "clear; TERM=xterm-256color COLORTERM=truecolor R3_NO_UPDATE_CHECK=1 r3 --colors $1 0fff41f" Enter; sleep 4; }

HOME=$DEMO_HOME PATH="$DEMO_HOME/bin:$PATH" t -f /dev/null new-session -d -s demo -x 120 -y 32 -c "$CLONE"
trap 't kill-server' EXIT

for size in "120 32 wide" "62 34 narrow"; do
  read -r w h s <<<"$size"
  t resize-window -t demo -x "$w" -y "$h"
  for p in paper paper-night; do
    mv "$ov"/*.json "$OUT/aside/"
    run $p; cap $p/$s-before; keys g; cap $p/$s-g; keys g; cap $p/$s-running 1.5; keys q
    sleep 1; pkill -f 'sleep 301' || true
    mv "$OUT/aside/"*.json "$ov/"
    run $p; cap $p/$s-done; keys q
  done
  for p in textual-dark tokyo-night catppuccin gruvbox github-light; do run $p; cap $s-$p; keys q; done
done

prompts="$DEMO_HOME/Library/Application Support/r3/prompts"; mkdir -p "$prompts"
t send-keys -t demo "stty -tabs" Enter   # a redraw with tabs would shift the border
for p in paper paper-night; do
  # Code Area page and a Change, at 140x36.
  t resize-window -t demo -x 140 -y 36
  run $p
  keys j j Enter; for _ in $(seq 16); do keys k; done; keys h j j; cap $p/codearea
  keys j x j; cap $p/diff; keys q
  rm -f "$DEMO_HOME/Library/Application Support/r3/reviewed/mpangrazzi/r3/"*.json   # undo the x
  # The prompts in the G panel, with the one for Risks changed.
  printf '%s\n' 'Look for what breaks when an agent CLI is missing, slow or logged out.' \
    'Then follow /security-review for anything that reads user input.' > "$prompts/risks.md"
  t resize-window -t demo -x 120 -y 17
  run $p; keys G j j j j j j PageDown; cap $p/prompts; keys Escape q
  rm "$prompts/risks.md"
done
