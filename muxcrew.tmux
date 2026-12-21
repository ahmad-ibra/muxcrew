#!/bin/sh
# TPM runs executable *.tmux files when the tmux configuration loads.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
binary=$(command -v muxcrew || true)
if [ -z "$binary" ] && [ -x "$root/bin/muxcrew" ]; then binary=$root/bin/muxcrew; fi
if [ -z "$binary" ]; then
    tmux display-message "MuxCrew: install the binary first (see README)"
    exit 1
fi
# Popup commands are shell strings. Quote the path and use tmux's q: format
# for the invoking client, even when a path contains spaces.
quoted=$(printf '%s' "$binary" | sed "s/'/'\\\\''/g")
key=$(tmux show-option -gqv @muxcrew-key)
tmux bind-key "${key:-g}" display-popup -E -w 90% -h 80% "'$quoted' view #{q:client_name}"
tmux set-option -gu @muxcrew-stop
tmux run-shell -b "'$quoted' monitor"
