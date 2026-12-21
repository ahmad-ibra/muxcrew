# Update the Homebrew package

The repository doubles as the tap. Each stable formula points to an immutable Git commit. Make sure that source includes the plugin script and Go module.

1. In `Formula/muxcrew.rb`, set the full Git revision and update the version. For packaging-only changes to the same version, increment the formula revision.
2. Verify the pinned revision is available from the public repository.
3. Test the candidate in a local tap with `brew install --build-from-source <tap>/muxcrew`, `brew test <tap>/muxcrew`, and `brew style <tap>/muxcrew`.

After the formula lands on main, an existing installation can update with `brew update && brew upgrade muxcrew`.
