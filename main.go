package main

import (
	"errors"
	"fmt"
	"os"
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
	case "list":
		rows, err := displayRows()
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
	case "stop":
		_, err := tm("set-option", "-g", "@muxcrew-stop", "1")
		return err
	case "monitor":
		return monitor()
	case "event":
		if len(args) == 2 {
			return record(args[1], os.Stdin)
		}
	case "hooks":
		if len(args) == 2 && (args[1] == "install" || args[1] == "remove") {
			return configureHooks(args[1] == "install")
		}
	case "help", "--help", "-h":
		fmt.Println("muxcrew list | view [client] | monitor | stop | hooks install | hooks remove")
		return nil
	}
	return errors.New("unknown arguments (try muxcrew help)")
}
