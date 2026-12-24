# MuxCrew

Track Codex and Claude Code across tmux windows. Press **prefix + g** to preview an agent’s output, jump to its pane, or answer a prompt. The default tmux prefix is Ctrl-b.

![Agent picker with window names, states, and a pane preview](docs/picker.png)

## Install

```sh
brew tap ahmad-ibra/muxcrew https://github.com/ahmad-ibra/muxcrew
brew install ahmad-ibra/muxcrew/muxcrew
muxcrew hooks install
```

Add the line printed by this command to `~/.tmux.conf`:

```sh
printf 'run-shell "%s/share/muxcrew/muxcrew.tmux"\n' "$(brew --prefix muxcrew)"
```

Run `tmux source-file ~/.tmux.conf`. Start or resume `codex` or `claude` inside tmux and trust the MuxCrew hooks when prompted. In Codex, check `/hooks` and keep `thread-id` in the terminal title so sessions sharing a daemon can be identified.

**Migrating from source?** Remove the old MuxCrew plugin line, manual picker binding, and any MuxCrew symlink shadowing Homebrew. Run `muxcrew hooks install` with the Homebrew binary. After reloading the config, the running server still holds the old status segment: check `tmux show -gv status-right` and set it again without the old `#(... status)` entry, as in [live removal](docs/remove.md).

## Keys

| Key | Action |
| --- | --- |
| Prefix + g | Open on the current agent, or the first agent from a shell pane. |
| Prefix + a | Cycle through pending input requests, then finished agents. Oldest first in each group. |
| ? | Show all shortcuts for the current view. Esc returns. |
| j / k or ↓ / ↑ | Select the next or previous agent. |
| h / l or ← / → | Pan the preview. |
| Tab | Toggle scrollback. Use hjkl or arrows to scroll. |
| Enter | Jump to the selected pane. |
| 0–9 | Jump by tmux window number. |
| r / F12 | Interact with the agent / return to the picker. |
| R | Rename the window and the selected agent conversation. Ctrl-u clears, Esc cancels editing, Enter saves. |
| S, then Enter | Resume saved agents in their restored panes. Esc cancels. |
| s, then 1 or 2 | Snooze an input request for 10 or 30 minutes. |
| q or Esc | Close the picker. |

The picker shows a spinner during a rename or any slow operation. Prefix + a shows one in the tmux status line while it finds the next agent.

Resume a renamed conversation with `codex resume "name"` or `claude --resume "name"` from its project directory. If the picker reports that only the window was renamed, let the agent emit a hook and retry **R**.

With tmux-resurrect, save the layout as usual. tmux-continuum autosaves also include agent details. After restoring the layout, press **prefix + g**, then **Shift-S**. Review the panes and press **Enter**. MuxCrew opens each saved conversation in its original directory and skips running agents and busy panes. Older snapshots without a conversation ID open the agent’s own resume picker.

Details shows the latest tool or input request during a turn. After completion, it shows a short excerpt from the final reply when available.

The status bar counts pending input requests and unseen completions. Visiting a finished pane clears its count. Prefix + a can still return to it until its state changes. A snoozed request returns if it still needs input. To change the jump key, set `@muxcrew-next-key` before loading the plugin.

## Agent states and alerts

`muxcrew list` shows each tracked foreground agent, its window, state, and tmux target.

| State | Meaning |
| --- | --- |
| Tracking | Agent detected, awaiting its first hook event. |
| Idle | Session started or a turn stopped early. |
| Working | Processing a prompt. |
| Needs input | Waiting for an answer or approval. |
| Finished | Turn complete. |

Both macOS and Linux show alerts in tmux. On macOS, allow **terminal-notifier** in System Settings → Notifications. Click a desktop alert to jump to the agent. Input requests use the default sound. Finished turns use Pop.

## Upgrade or remove

Run `brew update && brew upgrade muxcrew`. On Linux, rerun `muxcrew hooks install` after upgrades to refresh the executable path. Reload your tmux config for binding changes.

To uninstall, run `muxcrew hooks remove`, remove the plugin line from `~/.tmux.conf`, then run `brew uninstall muxcrew`. See [live removal](docs/remove.md) to unload bindings from running sessions.

For [source and TPM installation](docs/install-source.md), use tmux 3.4+ and Go 1.27.3+.
