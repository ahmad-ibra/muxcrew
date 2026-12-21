package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func monitor() error {
	server, err := tm("display-message", "-p", "#{pid}")
	if err != nil {
		return err
	}
	if _, err = strconv.Atoi(server); err != nil {
		return err
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "muxcrew")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "monitor-"+server+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); errors.Is(err, syscall.EWOULDBLOCK) {
		return nil
	} else if err != nil {
		return err
	}
	old := map[string]string{}
	for {
		live, err := tm("display-message", "-p", "#{pid}")
		stop, _ := tm("show-options", "-gqv", "@muxcrew-stop")
		if stop == "1" {
			return nil
		}
		if err != nil || live != server {
			return nil
		}
		rows, err := inventory()
		if err != nil {
			return err
		}
		next := map[string]string{}
		for _, p := range rows {
			key := fmt.Sprintf("%s:%d", p.ID, p.PID)
			s := p.State
			if s == "Tracking" {
				if raw, err := preview(p.ID); err == nil {
					s = screenState(raw)
				}
			}
			if s == "Tracking" {
				s = old[key]
				if s == "" {
					s = "Tracking"
				}
			}
			summary := fmt.Sprintf("%d:%s", p.PID, s)
			if s != old[key] {
				_, _ = tm("set-option", "-p", "-t", p.ID, "@muxcrew_seen", summary)
				if p.State == "Tracking" && (s == "Needs input" || s == "Finished" && old[key] != "") {
					notify(p, s)
				}
			}
			next[key] = s
		}
		old = next
		time.Sleep(time.Second)
	}
}
func notify(p Pane, state string) {
	setting, _ := tm("show-option", "-gqv", "@muxcrew-notifications")
	stop, _ := tm("show-option", "-gqv", "@muxcrew-stop")
	if setting == "off" || stop == "1" {
		return
	}
	title := p.Window + " · " + p.Agent
	clients, _ := tm("list-clients", "-F", "#{client_name}")
	for _, c := range strings.Split(clients, "\n") {
		if c != "" {
			_, _ = tm("display-message", "-c", c, "-l", title+" · "+state)
		}
	}
	switch runtime.GOOS {
	case "darwin":
		sound := "default"
		if state == "Finished" {
			sound = "Pop"
		}
		// Pass titles as argv so user window names never become AppleScript source.
		_, _ = cmd("osascript", "-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv) sound name (item 3 of argv)", "-e", "end run", "--", title, state, sound)
	case "linux":
		_, _ = cmd("notify-send", "--app-name=MuxCrew", "--", title, state)
	}
}
