package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/almonk/bontree/config"
	"github.com/almonk/bontree/ipc"
	"github.com/almonk/bontree/theme"
	"github.com/almonk/bontree/ui"
	tea "github.com/charmbracelet/bubbletea"
)

// Version is set at build time via -ldflags
var Version = "dev"

func main() {
	args := os.Args[1:]
	if len(args) > 0 && (args[0] == "-v" || args[0] == "--version") {
		fmt.Printf("bontree %s\n", Version)
		os.Exit(0)
	}
	if len(args) > 0 && args[0] == "ctl" {
		if err := runCtl(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %s\n", err)
			os.Exit(1)
		}
		return
	}

	startup, positionals, err := parseStartupArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s\n", err)
		os.Exit(1)
	}
	session := ipc.ResolveServerSession(startup.session)
	if startup.printSession {
		fmt.Println(session)
		return
	}

	rootPath, focusPath, err := resolveLaunchPaths(positionals)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s\n", err)
		os.Exit(1)
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Config error: %s\n", err)
		os.Exit(1)
	}

	// Load theme if configured
	if cfg.Theme != "" {
		t, err := theme.Load(cfg.Theme)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Theme error: %s\n", err)
			os.Exit(1)
		}
		ui.ApplyTheme(t)
	}

	model, err := ui.NewWithFocusAndSession(rootPath, focusPath, session, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error building tree: %s\n", err)
		os.Exit(1)
	}
	defer model.Close()

	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseAllMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %s\n", err)
		os.Exit(1)
	}
}

type startupOptions struct {
	session      string
	printSession bool
}

func parseStartupArgs(args []string) (startupOptions, []string, error) {
	var opts startupOptions
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--session":
			if i+1 >= len(args) {
				return opts, nil, fmt.Errorf("--session requires a value")
			}
			i++
			opts.session = args[i]
		case "--print-session":
			opts.printSession = true
		default:
			if strings.HasPrefix(a, "-") {
				return opts, nil, fmt.Errorf("unknown option %q", a)
			}
			positional = append(positional, a)
		}
	}
	return opts, positional, nil
}

func resolveLaunchPaths(args []string) (string, string, error) {
	switch len(args) {
	case 0:
		return ".", "", nil
	case 1:
		info, err := os.Stat(args[0])
		if err != nil {
			return "", "", err
		}
		if info.IsDir() {
			return args[0], "", nil
		}
		return filepath.Dir(args[0]), args[0], nil
	case 2:
		rootPath := args[0]
		info, err := os.Stat(rootPath)
		if err != nil {
			return "", "", err
		}
		if !info.IsDir() {
			return "", "", fmt.Errorf("%s is not a directory", rootPath)
		}

		focusPath := args[1]
		if !filepath.IsAbs(focusPath) {
			focusPath = filepath.Join(rootPath, focusPath)
		}
		if _, err := os.Stat(focusPath); err != nil {
			return "", "", err
		}
		return rootPath, focusPath, nil
	default:
		return "", "", fmt.Errorf("usage: bontree [path] [focus-path]")
	}
}

func runCtl(args []string) error {
	session := ""
	i := 0
	for i < len(args) {
		if args[i] != "--session" {
			break
		}
		if i+1 >= len(args) {
			return fmt.Errorf("--session requires a value")
		}
		session = args[i+1]
		i += 2
	}
	if i >= len(args) {
		return fmt.Errorf("usage: bontree ctl [--session <name>] <command>")
	}

	command := args[i]
	commandArgs := args[i+1:]

	if command == "sessions" {
		return runCtlSessions()
	}

	session = ipc.ResolveClientSession(session)
	if strings.TrimSpace(session) == "" {
		return fmt.Errorf("session is required (use --session or BONTREE_SESSION, or run `bontree ctl sessions`)")
	}

	request, err := parseCtlCommand(command, commandArgs)
	if err != nil {
		return err
	}
	resp, err := ipc.SendToSession(session, request, 2*time.Second)
	if err != nil {
		return err
	}
	printResponse(resp)
	return nil
}

func parseCtlCommand(command string, args []string) (ipc.Request, error) {
	req := ipc.Request{Command: command}
	switch command {
	case ipc.CommandPing, ipc.CommandStatus, ipc.CommandRefresh:
		if len(args) != 0 {
			return req, fmt.Errorf("%s takes no arguments", command)
		}
		return req, nil

	case ipc.CommandFocus:
		path, _, err := parsePathFlags(args)
		if err != nil {
			return req, err
		}
		req.Path = path
		return req, nil

	case ipc.CommandSetRoot:
		root, focus, err := parsePathFlags(args)
		if err != nil {
			return req, err
		}
		req.Path = root
		req.FocusPath = focus
		return req, nil

	default:
		return req, fmt.Errorf("unknown command %q", command)
	}
}

func parsePathFlags(args []string) (string, string, error) {
	var path string
	var focus string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--path":
			if i+1 >= len(args) {
				return "", "", fmt.Errorf("--path requires a value")
			}
			i++
			path = args[i]
		case "--focus":
			if i+1 >= len(args) {
				return "", "", fmt.Errorf("--focus requires a value")
			}
			i++
			focus = args[i]
		default:
			return "", "", fmt.Errorf("unknown option %q", args[i])
		}
	}
	if strings.TrimSpace(path) == "" {
		return "", "", fmt.Errorf("--path is required")
	}
	return path, focus, nil
}

func runCtlSessions() error {
	infos, err := ipc.ListSessions()
	if err != nil {
		return err
	}
	if len(infos) == 0 {
		fmt.Println("No sessions found")
		return nil
	}
	fmt.Println("SESSION\tPID\tALIVE\tROOT")
	for _, info := range infos {
		alive := "no"
		if info.Alive {
			alive = "yes"
		}
		fmt.Printf("%s\t%d\t%s\t%s\n", info.Session, info.PID, alive, info.RootPath)
	}
	return nil
}

func printResponse(resp ipc.Response) {
	if resp.Message != "" {
		fmt.Println(resp.Message)
	}
	if isStatusLikeResponse(resp) {
		if resp.Root != "" {
			fmt.Printf("root: %s\n", resp.Root)
		}
		if resp.Focused != "" {
			fmt.Printf("focused: %s\n", resp.Focused)
		}
	}
}

func isStatusLikeResponse(r ipc.Response) bool {
	return r.Root != "" || r.Focused != ""
}
