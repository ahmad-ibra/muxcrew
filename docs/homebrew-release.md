# Update the Homebrew package

The repository doubles as the tap. Each stable formula points to GitHub's source archive of one full commit SHA and records its checksum. Make sure that source includes the plugin script and Go module.

1. In `Formula/muxcrew.rb`, set `url` to `https://github.com/ahmad-ibra/muxcrew/archive/<full-commit-sha>.tar.gz` and update the version. For packaging-only changes to the same version, increment the formula revision.
2. Download that archive from the public repository with `curl -fLO <url>`, run `shasum -a 256` on the file, and set `sha256` to the result. Homebrew refuses to install an archive whose checksum differs.
3. Test the candidate in a local tap with `brew install --build-from-source <tap>/muxcrew`, `brew test <tap>/muxcrew`, and `brew style <tap>/muxcrew`.

After the formula lands on main, an existing installation can update with `brew update && brew upgrade muxcrew`.
