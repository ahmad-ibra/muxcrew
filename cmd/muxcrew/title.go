package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

const managedID = "\"thread-id\", # muxcrew: pane identity\n"
const defaultID = "\"thread-id\", # muxcrew: default pane title\n"
const defaultTitle = "[" + defaultID + "\"activity\", \"thread-name\", \"project-name\"]"

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func editTitle(path string, install bool) error {
	info, _ := os.Lstat(path)
	link := info != nil && info.Mode()&os.ModeSymlink != 0
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if _, e := os.Lstat(path); e == nil || !os.IsNotExist(err) {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	updated, err := titleConfig(old, install)
	if err != nil || bytes.Equal(old, updated) {
		return err
	}
	if !install && len(updated) == 0 && !link {
		return os.Remove(path)
	}
	perm := os.FileMode(0600)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return atomicWrite(path, updated, perm)
}

type titleLocation struct {
	insert int
	key    string
	suffix string
	value  int
	start  int
}

// Locate the target in the original text. Formatting, comments, and all other
// tables remain byte-for-byte intact, including settings owned by Codex.
func locateTitle(data []byte) titleLocation {
	loc := titleLocation{key: "tui.terminal_title", suffix: "\n", value: -1}
	var p unstable.Parser
	p.Reset(data)
	inTUI, global := false, true
	for p.NextExpression() {
		n := p.Expression()
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			inTUI, global = n.Kind == unstable.Table && keysMatch(n, "tui"), false
			if inTUI {
				end := int(n.Child().Raw.Offset + n.Child().Raw.Length)
				off := bytes.IndexByte(data[end:], '\n')
				loc.key = "terminal_title"
				if off >= 0 {
					loc.insert = end + off + 1
				} else {
					loc.insert = len(data)
				}
			}
		case unstable.KeyValue:
			if global && keysMatch(n, "tui") && n.Value().Kind == unstable.InlineTable {
				obj := n.Value()
				loc.insert = int(obj.Raw.Offset) + 1
				loc.key = "terminal_title"
				loc.suffix = ""
				if obj.Child() != nil {
					loc.suffix = ", "
				}
				for c := obj.Child(); c != nil; c = c.Next() {
					if keysMatch(c, "terminal_title") {
						loc.setValue(c, data)
						return loc
					}
				}
			} else if inTUI && keysMatch(n, "terminal_title") || global && keysMatch(n, "tui", "terminal_title") {
				loc.setValue(n, data)
				return loc
			}
		}
	}
	return loc
}

func keysMatch(n *unstable.Node, want ...string) bool {
	it := n.Key()
	for _, k := range want {
		if !it.Next() || string(it.Node().Data) != k {
			return false
		}
	}
	return !it.Next()
}

func (loc *titleLocation) setValue(n *unstable.Node, data []byte) {
	it := n.Key()
	first := true
	end := 0
	for it.Next() {
		r := it.Node().Raw
		if first {
			loc.start = int(r.Offset)
			first = false
		}
		end = int(r.Offset + r.Length)
	}
	// Semantic validation has already established that the value is an array.
	loc.value = end + bytes.IndexByte(data[end:], '[')
}

func titleConfig(data []byte, install bool) ([]byte, error) {
	var cfg struct {
		TUI struct {
			Title []string `toml:"terminal_title"`
		} `toml:"tui"`
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	loc := locateTitle(data)
	text := string(data)
	if install {
		if slices.Contains(cfg.TUI.Title, "thread-id") {
			return data, nil
		}
		if loc.value >= 0 {
			pos := loc.value + 1
			text = text[:pos] + managedID + text[pos:]
		} else {
			line := loc.key + " = " + defaultTitle + loc.suffix
			if loc.insert == len(text) && loc.insert > 0 && loc.suffix == "\n" && text[loc.insert-1] != '\n' {
				line = "\n" + line
			}
			text = text[:loc.insert] + line + text[loc.insert:]
		}
	} else {
		if loc.value < 0 || !(strings.HasPrefix(text[loc.value+1:], managedID) || strings.HasPrefix(text[loc.value+1:], defaultID)) {
			return data, nil
		}
		if strings.HasPrefix(text[loc.value:], defaultTitle) {
			end := loc.value + len(defaultTitle)
			// Only remove a generated assignment with its original punctuation.
			for _, key := range []string{"terminal_title", "tui.terminal_title"} {
				if text[loc.start:loc.value] != key+" = " {
					continue
				}
				for _, suffix := range []string{"\n", ", ", "}"} {
					if strings.HasPrefix(text[end:], suffix) {
						if suffix != "}" {
							end += len(suffix)
						}
						return []byte(text[:loc.start] + text[end:]), nil
					}
				}
			}
		}
		pos := loc.value + 1
		text = text[:pos] + strings.TrimPrefix(strings.TrimPrefix(text[pos:], managedID), defaultID)
	}
	if err := toml.Unmarshal([]byte(text), &cfg); err != nil {
		return nil, fmt.Errorf("editing tui.terminal_title: %w", err)
	}
	return []byte(text), nil
}
