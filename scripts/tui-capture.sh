#!/usr/bin/env bash
# Capture the terminal UI in a headless tmux: My library (one install, one hand-made skill),
# then tab to the public library to browse, read, vote. Writes ANSI dumps and
# HTML pages (for screenshots) into OUT. Needs a local `wrangler dev` for the vote step.
# Usage: scripts/tui-capture.sh BINARY OUT [dark|light] [API]
set -euo pipefail
bin=$1 out=$2 mode=${3:-dark} api=${4:-http://127.0.0.1:8787}
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$out"
home=$(mktemp -d)
mkdir -p "$home/.claude/skills/release-notes"
printf -- '---\nname: release-notes\ndescription: Draft release notes from merged pull requests.\n---\n\n# Release notes\n\nGroup merged pull requests by feature, fix and chore.\n' > "$home/.claude/skills/release-notes/SKILL.md"
env -i HOME="$home" XDG_STATE_HOME="$home/state" XDG_DATA_HOME="$home/data" MYSTERION_API="$api" "$bin" install fabric-extract-wisdom >/dev/null
if [ "$mode" = light ]; then bg='#E6E1D6' fg='#1D1A16'; else bg='#0C0B0A' fg='#CFC9BE'; fi
sock=mysterion-cap-$$
t() { tmux -L "$sock" "$@"; }
t -f /dev/null new-session -d -s cap -x 150 -y 42 \
  "env -i HOME=$home XDG_STATE_HOME=$home/state XDG_DATA_HOME=$home/data TERM=xterm-256color COLORTERM=truecolor MYSTERION_API=$api $bin tui"
t set -g window-style "bg=$bg,fg=$fg"
t set -g default-terminal xterm-256color
trap 't kill-server 2>/dev/null || true' EXIT
snap() {
  sleep "${2:-1}"
  t capture-pane -t cap -e -p > "$out/$mode-$1.ansi"
  python3 "$here/ansi2html.py" "$bg" "$fg" < "$out/$mode-$1.ansi" > "$out/$mode-$1.html"
}
snap mine 2
t send-keys -t cap Tab
snap browse
t send-keys -t cap j j j
snap browse-moved
t send-keys -t cap Enter
snap read
t send-keys -t cap v
snap vote 3
t send-keys -t cap Escape
sleep 0.5 # alone, or tmux reads Escape and the next key as one Alt key
t send-keys -t cap / d e b u g
snap search
echo "captured $mode into $out"
