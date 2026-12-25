class Muxcrew < Formula
  desc "Track Codex and Claude Code agents in tmux"
  homepage "https://github.com/ahmad-ibra/muxcrew"
  url "https://github.com/ahmad-ibra/muxcrew/archive/84d9ae1eb31435e1a4fe134d3a9495e8d09005d3.tar.gz"
  version "0.1.6"
  sha256 "358662d6a4de97b10eab5ae91ae92868b068791be65fd63e97f5018dbeae6361"
  license "MIT"

  depends_on "go" => :build
  depends_on "tmux"

  on_macos do
    depends_on "terminal-notifier"
  end

  def install
    system "go", "build", *std_go_args, "./cmd/muxcrew"
    libexec.install "muxcrew.tmux"
    if OS.mac?
      notifier = formula_opt_prefix("terminal-notifier")
      app = libexec/"MuxCrew.app"
      cp_r notifier/"terminal-notifier.app", app
      notice = notifier/"LICENSE.md"
      cp notice, app/"Contents/Resources/terminal-notifier-LICENSE.md" if notice.exist?
      plist = app/"Contents/Info.plist"
      system "/usr/bin/plutil", "-replace", "CFBundleIdentifier", "-string", "io.github.ahmad-ibra.muxcrew", plist
      system "/usr/bin/plutil", "-replace", "CFBundleName", "-string", "MuxCrew", plist
      system "/usr/bin/plutil", "-replace", "CFBundleDisplayName", "-string", "MuxCrew", plist
      system "/usr/bin/codesign", "--force", "--sign", "-", app
    end
    (pkgshare/"muxcrew.tmux").write_env_script opt_libexec/"muxcrew.tmux",
      PATH: "#{opt_bin}:#{HOMEBREW_PREFIX}/bin:$PATH"
  end

  test do
    assert_match "muxcrew list", shell_output("#{bin}/muxcrew help")
    ENV["CLAUDE_CONFIG_DIR"] = (testpath/"claude").to_s
    ENV["CODEX_HOME"] = (testpath/"codex").to_s
    system opt_bin/"muxcrew", "hooks", "install"
    hooks_path = testpath/"codex/hooks.json"
    commands = JSON.parse(hooks_path.read).fetch("hooks").fetch("Stop").flat_map { |group| group.fetch("hooks") }
    executable, *args = Shellwords.split(commands.fetch(0).fetch("command"))
    assert_equal (opt_bin/"muxcrew").realpath, Pathname(executable).realpath
    assert_equal %w[event codex # muxcrew-managed], args
    system opt_bin/"muxcrew", "hooks", "remove"
    refute_path_exists hooks_path

    if OS.mac?
      app = libexec/"MuxCrew.app"
      assert_equal "io.github.ahmad-ibra.muxcrew",
                   shell_output("/usr/bin/plutil -extract CFBundleIdentifier raw #{app}/Contents/Info.plist").strip
      system "/usr/bin/codesign", "--verify", "--strict", app
    end
    assert_predicate pkgshare/"muxcrew.tmux", :executable?
  end
end
