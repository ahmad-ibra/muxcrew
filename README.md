# MuxCrew

Manage Claude Code and Codex by their **tmux window names**. Press **prefix + g** to open a live picker. A waiting agent rises to the top; the preview shows its terminal. Notifications name the window at the time of the alert, including after a rename.

![MuxCrew picker showing five color-coded agent states and a pending input request](docs/picker.png)

### Install

Requires tmux 3.4 or newer on macOS or Linux. For a source install, clone the repository and build with Go 1.27.3 or newer:

```sh
git clone https://github.com/ahmad-ibra/muxcrew ~/.tmux/plugins/muxcrew
cd ~/.tmux/plugins/muxcrew
go build -o bin/muxcrew ./cmd/muxcrew
```

Tagged [releases](https://github.com/ahmad-ibra/muxcrew/releases) contain binaries for macOS and Linux on arm64 and amd64. To use one, extract its `muxcrew` binary into the clone’s `bin/` directory or onto the tmux server’s PATH.

Add this line to `~/.tmux.conf`, then run `tmux source-file ~/.tmux.conf` from an attached shell:

```tmux
run-shell '~/.tmux/plugins/muxcrew/muxcrew.tmux'
```

With [TPM](https://github.com/tmux-plugins/tpm), use `set -g @plugin 'ahmad-ibra/muxcrew'` instead, install with prefix + I, and ensure the binary is available as above. Existing agents stay in their panes.

### Track input requests and completed turns

To track agent states, register MuxCrew with both interactive CLIs. Using the binary from the source install:

```sh
~/.tmux/plugins/muxcrew/bin/muxcrew hooks install
```

Use a current Claude Code and Codex CLI with command-hook support. Review and trust the hooks in the clients when prompted (`/hooks` in Codex). Start using them in new agent sessions, or resume an existing conversation when convenient. The installer preserves other tools’ entries in Claude’s `settings.json` and Codex’s `hooks.json`. It honors `CLAUDE_CONFIG_DIR` and `CODEX_HOME`.

After setup, type `codex` in each tmux window. The installer adds `thread-id` to Codex’s terminal title and keeps your other title items. MuxCrew matches the conversation ID from each hook to the foreground Codex pane, including when several windows share a repository and the default Codex daemon. The picker and alerts use your tmux **window names**. If no pane or multiple panes match, the event is skipped. After upgrading from an earlier version, rerun `muxcrew hooks install`. A Codex client started before setup may need to resume the conversation to use the new title configuration. `muxcrew hooks remove` removes the title item added by setup.

| Picker status | Color | Meaning |
| --- | --- | --- |
| Needs input | Amber | The agent has requested approval or asked a question. |
| Finished | Green | The current turn completed. |
| Working | Blue | The agent is processing a prompt. |
| Tracking | Lavender | MuxCrew found the agent and is waiting for its first status event. |
| Idle | Slate | The session started, or the turn stopped after an interruption or error. |

A pane is listed when its foreground process is named `claude`, `claude-code`, `codex`, or `codex-cli`; an agent started through a wrapper that reports another process name, such as `node`, is not listed. A pane running several background jobs is represented by its foreground agent.

On macOS, allow notifications for **Script Editor** if prompted. The system notification uses the default sound for input and **Pop** for a finished turn. On macOS and Linux, tmux also displays alerts in attached clients.

### Use the picker

| Key | Action |
| --- | --- |
| j / k or ↓ / ↑ | Select the next or previous agent |
| h / l or ← / → | Pan left or right in the pane preview |
| Tab | Open a snapshot of the selected pane’s scrollback, with its terminal colors. Use h/j/k/l or the arrow keys to scroll. Press Tab again to return to the live picker. |
| Enter | Switch the invoking client to the selected window and pane |
| r | Interact with the actual agent in the popup, including its native approval dialog. Press **F12** to return to the picker. |
| 0–9 | Jump to an agent in that numbered window of the invoking session |
| q / Escape | Close the picker |

From a shell, `muxcrew list` prints each window name, agent, state, and tmux target (use the binary path if it is outside PATH). Outside the picker, ordinary tmux prefix + number bindings still select windows.

### Remove

Run `muxcrew hooks remove` using the installed binary, remove the plugin line from your tmux configuration, and unbind the picker with `tmux unbind-key g` and its interactive-mode key with `tmux unbind-key -n F12`. You can then delete the plugin checkout and binary. Your agent sessions continue running.
