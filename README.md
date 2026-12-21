# MuxCrew

Manage Claude Code and Codex by their **tmux window names**. Press **prefix + g** to open a live picker. A waiting agent rises to the top; the preview shows its terminal. Notifications name the window at the time of the alert, including after a rename.

![MuxCrew picker showing three agent windows and a pending input request](docs/picker.png)

### Install

Requires tmux 3.3 or newer on macOS or Linux. For a source install, clone the repository and build with Go 1.24 or newer:

```sh
git clone https://github.com/ahmad-ibra/muxcrew ~/.tmux/plugins/muxcrew
cd ~/.tmux/plugins/muxcrew
go build -o bin/muxcrew .
```

Tagged [releases](https://github.com/ahmad-ibra/muxcrew/releases) contain binaries for macOS and Linux on arm64 and amd64. To use one, extract its `muxcrew` binary into the clone’s `bin/` directory or onto the tmux server’s PATH.

Add this line to `~/.tmux.conf`, then run `tmux source-file ~/.tmux.conf` from an attached shell:

```tmux
run-shell '~/.tmux/plugins/muxcrew/muxcrew.tmux'
```

With [TPM](https://github.com/tmux-plugins/tpm), use `set -g @plugin 'ahmad-ibra/muxcrew'` instead, install with prefix + I, and ensure the binary is available as above. Reloading starts one monitor for the current tmux server. Existing agents stay in their panes.

### Track input requests and completed turns

For reliable events, register MuxCrew with both interactive CLIs. Using the binary from the source install:

```sh
~/.tmux/plugins/muxcrew/bin/muxcrew hooks install
```

Use a current Claude Code and Codex CLI with command-hook support. Review and trust the hooks in the clients when prompted (`/hooks` in Codex). Start using them in new agent sessions, or resume an existing conversation when convenient. The installer preserves other tools’ entries in Claude’s `settings.json` and Codex’s `hooks.json`. It honors `CLAUDE_CONFIG_DIR` and `CODEX_HOME`.

Tool approval and question events set **Needs input**. A stop event means **Finished** for the current turn. A new prompt sets **Working** again. For agents already running without hooks, MuxCrew discovers foreground processes immediately and recognizes common visible approval prompts and progress indicators. **Tracking** means no recognizable state has been observed yet. Screen detection is best effort; interactive clients and versions expose different prompts. A pane running several background jobs is represented by its foreground agent.

On macOS, allow notifications for **Script Editor** if prompted. The system notification uses the default sound for input and **Pop** for a finished turn. On Linux, desktop notifications require `notify-send` and a desktop notification service; the service controls sounds. tmux also displays alerts in attached clients. Set `@muxcrew-notifications off` to disable alerts.

### Use the picker

| Key | Action |
| --- | --- |
| ↑ / ↓ or k / j | Select an agent and preview its pane |
| Enter | Switch the invoking client to the selected window and pane |
| r | Interact with the actual agent in the popup, including its native approval dialog. Use prefix + d to return to the picker. |
| 0–9 | Jump to an agent in that numbered window of the invoking session |
| q / Escape | Close the picker |

From a shell, `muxcrew list` prints each window name, agent, state, and tmux target (use the binary path if it is outside PATH). Outside the picker, ordinary tmux prefix + number bindings still select windows. To choose another picker shortcut, set `set -g @muxcrew-key G` before the plugin loads.

### Remove

Run `muxcrew hooks remove` using the installed binary, remove the plugin line and any options you added to your tmux configuration, and unbind the picker with `tmux unbind-key g` (substitute your configured key). Stop the monitor with `muxcrew stop`. You can then delete the plugin checkout and binary. Your agent sessions continue running.
