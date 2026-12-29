#!/usr/bin/env bash
# Recapture the terminal frames on the site from a real r3, then pour them into index.html.
#
#   site/tools/capture.sh capture OUT   # run r3 in a private tmux server, write OUT/*.ansi
#   site/tools/capture.sh fill OUT      # convert OUT/*.ansi into site/index.html
#
# capture needs: R3 (an r3 binary), CLONE (a clone of mpangrazzi/r3 with origin on github.com),
# DEMO_HOME (a throwaway HOME, so your own r3 state is untouched) and a gh login.
# It never presses g twice: the AI frames expect an Overview of 0fff41f already cached in
# DEMO_HOME (open `r3 0fff41f` there once and press g g yourself). The "before" frames move
# that cache aside for a moment; the "running" frame puts a sleeping stand-in for claude on
# PATH, so r3 shows its real spinner without a model call.
# learn.ansi is not captured here: it is a second r3 learn run, at 120 columns, against stand-ins
# for gh and claude that print made-up comments and a made-up rule, with the HOME in its path
# rewritten to /Users/rita.
set -euo pipefail
cmd=${1:?capture or fill}; OUT=${2:?output dir}
here=$(cd "$(dirname "$0")" && pwd)

if [ "$cmd" = fill ]; then
  fill() { python3 "$here/ansi2html.py" "$OUT/$1.ansi" --into "$here/../index.html" --name "$2" "${@:3}"; }
  for s in wide narrow; do
    a=ai; [ $s = narrow ] && a=narrow
    fill $a-3-done hero-$s-done; fill $a-0-before hero-$s-before; fill $a-1-g hero-$s-g; fill $a-2-running hero-$s-running
    fill $s-pal-tokyo-night hero-$s-tokyo-night --fg '#c0caf5' --bg '#1a1b26'
    fill $s-pal-catppuccin hero-$s-catppuccin --fg '#cdd6f4' --bg '#1e1e2e'
    fill $s-pal-gruvbox hero-$s-gruvbox --fg '#ebdbb2' --bg '#282828'
    fill $s-pal-github-light hero-$s-github-light --fg '#0f172a' --bg '#ffffff'
  done
  # The Goal section shows only the Goal rows of the before and after captures.
  fill ai-0-before goal-before --lines 3:7; fill ai-3-done goal-after --lines 3:7
  fill codearea codearea; fill diff diff; fill prompts prompts; fill learn learn --lines 11:26
  exit
fi

: "${R3:?} ${CLONE:?} ${DEMO_HOME:?}"
mkdir -p "$OUT" "$DEMO_HOME/bin" "$DEMO_HOME/stub"
cp "$R3" "$DEMO_HOME/bin/r3"
printf '#!/bin/sh\nexec sleep 301\n' > "$DEMO_HOME/stub/claude"; chmod +x "$DEMO_HOME/stub/claude"
ov="$DEMO_HOME/Library/Caches/r3/overview/mpangrazzi/r3"   # macOS Cache root; ~/.cache/r3 on Linux

t() { tmux -L r3site "$@"; }
keys() { for k in "$@"; do t send-keys -t demo -- "$k"; sleep 0.4; done; }
cap() { sleep "${2:-0.8}"; t capture-pane -e -p -t demo > "$OUT/$1.ansi"; }
# TERM must not start with tmux/screen, or r3 falls back to 256 colors.
run() { t send-keys -t demo "clear; TERM=xterm-256color COLORTERM=truecolor $*" Enter; sleep 4; }

GH_TOKEN=$(gh auth token) HOME=$DEMO_HOME PATH="$DEMO_HOME/bin:$PATH" \
  t -f /dev/null new-session -d -s demo -x 120 -y 32 -c "$CLONE"
trap 't kill-server' EXIT

for size in "120 32 wide ai" "62 34 narrow narrow"; do
  read -r w h set pre <<<"$size"
  t resize-window -t demo -x "$w" -y "$h"
  mkdir -p "$OUT/aside"; mv "$ov"/*.json "$OUT/aside/"
  run r3 --colors textual-dark 0fff41f; cap $pre-0-before; keys g; cap $pre-1-g; keys Escape q
  run "PATH=$DEMO_HOME/stub:\$PATH r3 --colors textual-dark 0fff41f"; keys g g; cap $pre-2-running 1.5; keys q
  sleep 1; pkill -f 'sleep 301' || true
  mv "$OUT/aside/"*.json "$ov/"
  run r3 --colors textual-dark 0fff41f; cap $pre-3-done; keys q
  for p in tokyo-night catppuccin gruvbox github-light; do run r3 --colors $p 0fff41f; cap $set-pal-$p; keys q; done
done

# Code Area page and a Change, at 140x36.
t resize-window -t demo -x 140 -y 36
run r3 --colors textual-dark 0fff41f
keys j j Enter; for _ in $(seq 16); do keys k; done; keys h j j; cap codearea
keys j x j; cap diff; keys q
rm -f "$DEMO_HOME/Library/Application Support/r3/reviewed/mpangrazzi/r3/"*.json   # undo the x

# The prompts in the G panel, with the one for Risks changed.
prompts="$DEMO_HOME/Library/Application Support/r3/prompts"; mkdir -p "$prompts"
printf '%s\n' 'Look for what breaks when an agent CLI is missing, slow or logged out.' \
  'Then follow /security-review for anything that reads user input.' > "$prompts/risks.md"
t resize-window -t demo -x 120 -y 17
t send-keys -t demo "stty -tabs" Enter   # a redraw with tabs would shift the border
run r3 --colors textual-dark 0fff41f; keys G j j j j j j PageDown; cap prompts; keys Escape q
rm "$prompts/risks.md"
