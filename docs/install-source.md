# Install from source

With tmux 3.4+ and Go 1.27.3+, clone the repository and build the binary:

```sh
git clone https://github.com/ahmad-ibra/muxcrew
cd muxcrew
go build -o bin/muxcrew ./cmd/muxcrew
bin/muxcrew hooks install
```

Add `run-shell '/absolute/path/to/muxcrew/muxcrew.tmux'` to your tmux config and reload it with `tmux source-file ~/.tmux.conf`. Start or resume an agent to load its hooks.

With TPM, add `set -g @plugin 'ahmad-ibra/muxcrew'` to your tmux config and press prefix + I. Run the build and hook install commands in TPM’s MuxCrew checkout, then reload the config.

The macOS Homebrew package includes MuxCrew.app for per-app notification settings. Standalone builds use `terminal-notifier` for clickable desktop alerts. Without it, MuxCrew uses Script Editor notifications.

Tagged [releases](https://github.com/ahmad-ibra/muxcrew/releases) provide macOS and Linux binaries for arm64 and amd64. To skip the build, extract the matching binary into the checkout’s `bin/` directory before installing the hooks.
