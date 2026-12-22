package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudeRenameStaysInSelectedProject(t *testing.T) {
	const id = "210ec630-5ea5-48b4-bd1c-cdd178a941e7"
	store := t.TempDir()
	dir := filepath.Join(store, "projects", "my-project")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	if p := claudeProject(store, path, id); p != "my-project" {
		t.Fatal(p)
	}
	other := filepath.Join(t.TempDir(), id+".jsonl")
	for _, path := range []string{other, filepath.Join(dir, "subagents", id+".jsonl"), filepath.Join(dir, "wrong.jsonl")} {
		if p := claudeProject(store, path, id); p != "" {
			t.Fatalf("used %s as project %s", path, p)
		}
	}
	p := Pane{attention: attention{Thread: id, StoreDir: store, Project: "my-project"}}
	if err := renameClaude(p, "release"); err == nil {
		t.Fatal("created missing transcript")
	}
	if err := os.WriteFile(other, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, path); err != nil {
		t.Fatal(err)
	}
	if err := renameClaude(p, "release"); err == nil {
		t.Fatal("followed transcript symlink")
	}
	b, err := os.ReadFile(other)
	if err != nil || string(b) != "untouched" {
		t.Fatalf("%q: %v", b, err)
	}
}

func TestCodexSessionNameProtocol(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	const id = "210ec630-5ea5-48b4-bd1c-cdd178a941e7"
	script := `#!/bin/sh
test "$1" = app-server || exit 1
test "$2" = proxy && exit 1
read -r init || exit 1
echo '{"result":{},"id":1}'
read -r initialized || exit 1
read -r rename || exit 1
printf '%s\n' "$rename" > "$CODEX_HOME/request"
echo '{"method":"thread/name/updated"}'
echo '{"result":{},"id":2}'
`
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	p := Pane{attention: attention{Thread: id, StoreDir: dir}}
	name := `release "notes" ✓`
	if err := renameCodex(p, name); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "request"))
	if err != nil {
		t.Fatal(err)
	}
	var request struct {
		Method string
		Params struct{ ThreadID, Name string }
	}
	if err := json.Unmarshal(b, &request); err != nil || request.Method != "thread/name/set" || request.Params.ThreadID != id || request.Params.Name != name {
		t.Fatalf("%s: %v", b, err)
	}
}
