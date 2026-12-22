class Muxcrew < Formula
  desc "Track Codex and Claude Code agents in tmux"
  homepage "https://github.com/ahmad-ibra/muxcrew"
  url "https://github.com/ahmad-ibra/muxcrew/archive/3157a191021e6a35735894d176f661dbedbdcf44.tar.gz"
  version "0.1.1"
  sha256 "d7750b42e9b2c6734677d9f84e8a55a251fa697fb62284b0740b148c1d541be6"
  license "MIT"

  depends_on "go" => :build
  depends_on "tmux"

  on_macos do
    depends_on "terminal-notifier"
  end

  def install
    system "go", "build", *std_go_args, "./cmd/muxcrew"
    libexec.install "muxcrew.tmux"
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

    assert_predicate pkgshare/"muxcrew.tmux", :executable?
  end
end
