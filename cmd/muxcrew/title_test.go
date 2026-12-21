package main

import (
	"bytes"
	"github.com/pelletier/go-toml/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCodexTitleInstallRemove(t *testing.T) {
	for _, initial := range []string{"", "model = 'm'\n[projects.example]\ntrust_level='trusted'\n", "[tui]\nother=true\n", "tui = { other = true }\n", "tui = {}\n", "tui.other=true\n", "tui={terminal_title=['project-name']}\n", "[tui]\nterminal_title = [\n # keep this comment\n 'thread-name',\n]\n", "tui.terminal_title = [\"activity\", \"thread-name\", \"project-name\"]\n", "[tui]\nterminal_title = ['thread-id']\n", "[tui]\nterminal_title=[]\n"} {
		t.Run(initial, func(t *testing.T) {
			in := []byte(initial)
			got, err := titleConfig(in, true)
			if err != nil {
				t.Fatal(err)
			}
			var cfg struct {
				TUI struct {
					Title []string `toml:"terminal_title"`
				} `toml:"tui"`
			}
			if err = toml.Unmarshal(got, &cfg); err != nil || !slices.Contains(cfg.TUI.Title, "thread-id") {
				t.Fatalf("invalid configuration %s: %v", got, err)
			}
			again, err := titleConfig(got, true)
			if err != nil || !bytes.Equal(got, again) {
				t.Fatal("install did not converge", err)
			}
			out, err := titleConfig(again, false)
			if err != nil || string(out) != initial {
				t.Fatalf("restore: got %q want %q: %v", out, initial, err)
			}
		})
	}
}

func TestTitleRemovalPreservesLaterEdits(t *testing.T) {
	in, err := titleConfig([]byte("[tui]\n"), true)
	if err != nil {
		t.Fatal(err)
	}
	in = bytes.Replace(in, []byte(`"activity", `), nil, 1)
	out, err := titleConfig(in, false)
	if err != nil || string(out) != "[tui]\nterminal_title = [\"thread-name\", \"project-name\"]\n" {
		t.Fatalf("unexpected %q %v", out, err)
	}
}

// Contract: remove undoes install, so a file install created is gone again.
func TestTitleRemovalDeletesCreatedConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	for _, install := range []bool{true, false} {
		if err := editTitle(path, install); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); os.IsNotExist(err) == install {
			t.Fatalf("install=%v: unexpected config state: %v", install, err)
		}
	}
}
