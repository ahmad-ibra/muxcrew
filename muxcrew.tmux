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
tmux bind-key g display-popup -E -w 90% -h 80% "'$quoted' view #{q:client_name}"

tmux bind-key a run-shell -b "'$quoted' next #{q:client_name}"

# Keep the user's clock/theme and make sourcing this plugin idempotent.
# The status command emits its own separator only while attention is due.
segment="#('$quoted' status)"
right=$(tmux show-options -gv status-right)
case "$right" in
    *"$segment"*) ;;
    *) tmux set-option -g status-right "$segment$right" ;;
esac

# A private array index coexists with other plugins using the same hooks.
for hook in client-attached client-session-changed session-window-changed after-select-pane; do
    tmux set-hook -g "${hook}[47932]" "run-shell -b \"'$quoted' visit\""
done
