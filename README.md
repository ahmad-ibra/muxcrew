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

**Migrating from source?** Remove the old MuxCrew plugin line, manual picker binding, and any MuxCrew symlink shadowing Homebrew. Run `muxcrew hooks install` with the Homebrew binary. After reloading the config, the running server still holds the old status segment: check `tmux show -gv status-right` and set it again without the old MuxCrew `#(...)` entry, as in [live removal](docs/remove.md).

## Keys

The footer shows the most relevant actions for the selected agent. Press **?** for the [full shortcut guide](docs/shortcuts.png).

| Key | Action |
| --- | --- |
| Prefix + g | Open on the current agent, or the first agent from a shell pane. |
| Prefix + a | Visit pending input requests, then new or kept replies. Oldest first in each group. |
| ? | Show the complete shortcut guide. F1 also works while editing. Esc returns. |
| j / k or ↓ / ↑ | Select the next or previous agent. |
| h / l or ← / → | Pan the preview. |
| Tab | Toggle scrollback. Use hjkl or arrows to scroll. |
| Enter | Jump to the selected pane. |
| 0–9 | Jump by tmux window number. |
| r / F12 | Interact with the agent / return to the picker. |
| R | Rename the window and the selected agent conversation. Ctrl-u clears, Esc cancels editing, Enter saves. |
| S, then Enter | Resume saved agents in their restored panes. Esc cancels. |
| s, then 1 or 2 | Snooze an input request for 10 or 30 minutes. |
| u | Open provider usage, token spend and remaining plan limits. |
| i | Toggle between the inbox and all agents. |
| K / x | Keep a ready reply for later / dismiss it. |
| H | Show recent activity since your last visit, followed by earlier events. |
| d | Edit the selected agent’s next task. Enter saves. Save an empty draft to clear it. |
| D | Review a draft for a ready or idle agent. Enter opens its composer with the text inserted. Edit or send there, then F12 returns. |
| q or Esc | Close the picker. |

The picker shows a spinner during a rename or any slow operation. Prefix + a shows one in the tmux status line while it finds the next agent.

Resume a renamed conversation with `codex resume "name"` or `claude --resume "name"` from its project directory. If the picker reports that only the window was renamed, let the agent emit a hook and retry **R**.

With tmux-resurrect, save the layout as usual. tmux-continuum autosaves also include agent details. After restoring the layout, press **prefix + g**, then **Shift-S**. Review the panes and press **Enter**. MuxCrew opens each saved conversation in its original directory and skips running agents and busy panes. Older snapshots without a conversation ID open the agent’s own resume picker.

Details shows the command, file, or question behind a hook. After a turn it favors a follow-up question, a PR link, or an observed tool result. **H** shows up to 16 recent events. History and drafts stay in the live tmux pane and belong to its current agent.

The [tmux status bar](docs/status-bar.png) shows **Inbox 3 (1 input) · 2 working** when one agent needs an answer, two replies are waiting, and two agents are running. Press **prefix + a** for the next inbox item. An empty inbox shows **Inbox 0** while agents are present. The segment disappears when there are no agents. A reply arriving while you’re away stays unread, even in the active pane. Visiting the pane or pressing **x** clears the reply from the inbox. **K** keeps it there through visits until you dismiss it or start the next turn. Input requests stay until answered or snoozed. Set `@muxcrew-next-key` before loading the plugin to change the jump key.

## Token usage and spend

Press **prefix + g**, then **u** to open the [usage view](docs/usage.png). Each provider shows local tokens and estimated API cost over the last 30 days, alongside account limits in the units the provider reports. Each current budget or quota window has a bar showing the percentage used. Balances and local totals without a reported limit show their amounts only. Local cost estimates may differ from your bill. Missing data shows as unavailable.

Usage requires the optional [CodexBar CLI](https://github.com/steipete/CodexBar/blob/main/docs/cli.md). Install it with `brew tap steipete/tap` and `brew install --formula steipete/tap/codexbar`, or put the CLI release on your PATH. MuxCrew reads the local native-agent history and asks the signed-in CLIs for limits through CodexBar when you open Usage or press **r**. **Esc** returns to the picker.

## Agent states and alerts

`muxcrew list` shows each tracked foreground agent, its window, state, and tmux target.

| State | Meaning |
| --- | --- |
| Awaiting hook | Agent detected, awaiting its first hook event. |
| Idle | Session started or a turn stopped early. |
| Working | Processing a prompt. |
| Needs input | Waiting for an answer or approval. |
| Ready | The last turn ended. You can assign the next task. |

Both macOS and Linux show alerts in tmux. With Homebrew on macOS, desktop alerts come from **MuxCrew**. Run `muxcrew notifications test` to request permission and send a test banner. Then open **System Settings → Notifications → MuxCrew**, enable Desktop and Notification Center and choose **Persistent** to keep banners until dismissed. This preference applies only to MuxCrew. Click an agent alert to jump to its pane. Requests use the default sound and completed turns use Pop. Closing a Mac banner leaves the tmux inbox alone.

## Upgrade or remove

Run `brew update && brew upgrade muxcrew`. On Linux, rerun `muxcrew hooks install` after upgrades to refresh the executable path. Reload your tmux config for binding changes.

To uninstall, run `muxcrew hooks remove`, remove the plugin line from `~/.tmux.conf`, then run `brew uninstall muxcrew`. See [live removal](docs/remove.md) to unload bindings from running sessions.

For [source and TPM installation](docs/install-source.md), use tmux 3.4+ and Go 1.27.3+.
