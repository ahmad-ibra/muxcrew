# Remove MuxCrew from a running tmux server

Run `muxcrew hooks remove` before uninstalling the binary. Remove the MuxCrew plugin line from your tmux config.

Unbind the picker, jump key, and interactive shortcut. Substitute your configured jump key for `a`.

```sh
tmux unbind-key g
tmux unbind-key a
tmux unbind-key -n F12
for hook in client-attached client-session-changed session-window-changed window-pane-changed; do
    tmux set-hook -gu "${hook}[47932]"
done
```

Inspect `tmux show -gv status-right` and remove the MuxCrew `#(... status)` segment. Restore the previous `status-right-length` if the plugin added 30 columns. Remove its bookkeeping option with `tmux set -gu @muxcrew-status-length`. Keep your other status segments and bindings.

For Homebrew, run `brew uninstall muxcrew` and optionally `brew untap ahmad-ibra/muxcrew`. For a source install, remove the plugin checkout when you are finished with it.
