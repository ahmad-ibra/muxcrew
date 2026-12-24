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

To restore the previous tmux-resurrect hooks in the running server:

```sh
for hook in post-save-layout pre-restore-all pre-restore-pane-processes; do
    case "$(tmux show -gqv "@resurrect-hook-$hook")" in
        *muxcrew_recovery_hook)
            prior=$(tmux show -gqv "@muxcrew-original-$hook")
            if [ -n "$prior" ]; then tmux set -g "@resurrect-hook-$hook" "$prior"
            else tmux set -gu "@resurrect-hook-$hook"; fi ;;
    esac
    tmux set -gu "@muxcrew-original-$hook"
done
tmux set -gu @muxcrew-before-restore
```

Inspect `tmux show -gv status-right` and remove the MuxCrew `#(... status --bar)` segment (older installations use `#(... status)`). Restore the previous `status-right-length` if the plugin added 36 columns (30 before the inbox bar). Remove its bookkeeping options with `tmux set -gu @muxcrew-status-length` and `tmux set -gu @muxcrew-status-budget`. Keep your other status segments and bindings.

For Homebrew, run `brew uninstall muxcrew` and optionally `brew untap ahmad-ibra/muxcrew`. For a source install, remove the plugin checkout when you are finished with it.
