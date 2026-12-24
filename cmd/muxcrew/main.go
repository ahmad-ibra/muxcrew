package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "muxcrew:", err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 {
		args = []string{"view"}
	}
	switch args[0] {
	case "resume-here":
		return resumeHere()
	case "checkpoint":
		if len(args) == 2 {
			return checkpointAgents(args[1])
		}
	case "before-restore":
		return beforeRestore()
	case "restored":
		return markRestored()
	case "focus":
		if len(args) == 6 {
			err := focusAlert(server(args[1]), args[2], args[3], args[4], args[5])
			if err != nil && runtime.GOOS == "darwin" {
				_, _ = cmd("osascript", "-e", "on run argv", "-e", "display notification (item 1 of argv) with title \"MuxCrew\"", "-e", "end run", "--", err.Error())
			}
			return err
		}
	case "notifications":
		if len(args) == 2 && args[1] == "test" {
			return testNotification()
		}
	case "status":
		if len(args) > 1 && (len(args) != 2 || args[1] != "--bar") {
			break
		}
		rows, err := inventory()
		if err != nil {
			return err
		}
		c := countAgents(rows, time.Now().UnixNano())
		var label string
		if len(args) == 2 {
			label = c.statusBar()
		} else {
			label = c.inboxLabel()
		}
		if label != "" {
			fmt.Print(label + "  ")
		}
		return nil
	case "next":
		if len(args) == 2 {
			return jumpWaiting(args[1])
		}
	case "visit":
		s, err := localServer()
		if err != nil {
			return err
		}
		return visitVisible(s)
	case "remind":
		if len(args) == 3 {
			until, err := strconv.ParseInt(args[2], 10, 64)
			if err != nil {
				return err
			}
			s, err := localServer()
			if err != nil {
				return err
			}
			return remind(s, args[1], until)
		}
	case "list":
		rows, err := inventory()
		if err != nil {
			return err
		}
		for _, r := range rows {
			fmt.Printf("%s\t%s\t%s\t%s\n", r.Window, r.Agent, r.State, r.Target())
		}
		return nil
	case "view":
		client := ""
		if len(args) > 1 {
			client = args[1]
		}
		return dashboard(client)
	case "event":
		if len(args) == 2 {
			return record(args[1], os.Stdin)
		}
	case "hooks":
		if len(args) == 2 && (args[1] == "install" || args[1] == "remove") {
			return configureHooks(args[1] == "install")
		}
	case "help", "--help", "-h":
		fmt.Println("muxcrew list | status [--bar] | next CLIENT | view [client] | notifications test | hooks install | hooks remove")
		return nil
	}
	return errors.New("unknown arguments (try muxcrew help)")
}
