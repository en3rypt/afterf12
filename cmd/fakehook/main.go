// Command fakehook runs a hook command the way Claude Code would, or with -login
// the way Codex would. It is used in development and tests only.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
)

// ours matches the address in a handler installed by the agent.
var ours = regexp.MustCompile(`127\.0\.0\.1:\d+/hook/v1/`)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run returns the exit code of the hook command, or 2 if it could not be run.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("fakehook", flag.ContinueOnError)
	flags.SetOutput(stderr)
	command := flags.String("command", "", "hook command to run")
	settings := flags.String("settings", "", "settings file to take the command from")
	event := flags.String("event", "", "event name, used with -settings")
	payload := flags.String("payload", "", "file sent to the command on stdin")
	login := flags.Bool("login", false, "run the command in a login shell, as Codex does")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	fromFile := *settings != "" && *event != ""
	if *payload == "" || (*command != "") == fromFile || (*command != "" && (*settings != "" || *event != "")) {
		fmt.Fprintln(stderr, "usage: fakehook (-command <string> | -settings <file> -event <name>) -payload <file> [-login]")
		return 2
	}
	if fromFile {
		found, err := installedCommand(*settings, *event)
		if err != nil {
			fmt.Fprintln(stderr, "fakehook:", err)
			return 2
		}
		*command = found
	}

	in, err := os.Open(*payload)
	if err != nil {
		fmt.Fprintln(stderr, "fakehook:", err)
		return 2
	}
	defer in.Close()

	mode := "-c"
	if *login {
		mode = "-lc"
	}
	cmd := exec.Command("/bin/sh", mode, *command)
	cmd.Stdin = in
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode()
	default:
		fmt.Fprintln(stderr, "fakehook:", err)
		return 1
	}
}

// installedCommand returns the agent's command for event in a settings file.
func installedCommand(path, event string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var file struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return "", err
	}
	var groups []struct {
		Hooks []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	}
	if raw, found := file.Hooks[event]; found {
		if err := json.Unmarshal(raw, &groups); err != nil {
			return "", err
		}
	}
	for _, g := range groups {
		for _, h := range g.Hooks {
			if ours.MatchString(h.Command) {
				return h.Command, nil
			}
		}
	}
	return "", fmt.Errorf("No hook for %s in %s", event, path)
}
