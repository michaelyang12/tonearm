// Package cli is tonearm's command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/michaelyang12/tonearm/internal/config"
	"github.com/michaelyang12/tonearm/internal/spindle"
	"github.com/michaelyang12/tonearm/internal/store"
)

var version = "dev"

// app carries what every command needs. Tests build one with temp paths.
type app struct {
	paths  config.Paths
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	now    func() time.Time

	jsonOut bool

	db   *store.DB
	docs Docs
}

// Docs are the agent instructions built into the binary. Build them with
// NewDocs.
type Docs struct {
	Agents string
	Skill  string
	// TrackLookup is AGENTS.md's "Finding a track" section, which station
	// refill prompts include.
	TrackLookup string
}

// Execute runs the CLI and returns the process exit code.
func Execute(docs Docs) int {
	paths, err := config.DefaultPaths()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error: "+err.Error())
		return exitError
	}
	a := &app{paths: paths, stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, now: time.Now, docs: docs}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return a.run(ctx, os.Args[1:])
}

func (a *app) run(ctx context.Context, args []string) int {
	root := a.rootCmd()
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" || arg == "--json=true" {
			a.jsonOut = true
		}
	}
	if err := commandFirst(root, args); err != nil {
		return a.printError(err)
	}
	root.SetArgs(args)
	root.SetIn(a.stdin)
	root.SetOut(a.stdout)
	root.SetErr(a.stderr)
	cmd, err := root.ExecuteContextC(ctx)
	a.close()
	if err == nil {
		return 0
	}
	if cmd == nil {
		cmd = root
	}
	if strings.HasPrefix(err.Error(), "unknown command") {
		err = usageError(cmd, err)
	}
	return a.printError(err)
}

func versionString() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

// commandFirst refuses flags written before the end of the command
// (tonearm --json now): agent permission rules match commands by their
// first words, so a command must start with its full name.
func commandFirst(root *cobra.Command, args []string) error {
	cmd, _, err := root.Find(args)
	if err != nil || cmd == root {
		return nil
	}
	var path []*cobra.Command
	for c := cmd; c != root; c = c.Parent() {
		path = append([]*cobra.Command{c}, path...)
	}
	in := func(c *cobra.Command, arg string) bool { return arg == c.Name() || slices.Contains(c.Aliases, arg) }
	ok := len(args) >= len(path)
	for i := 0; ok && i < len(path); i++ {
		ok = in(path[i], args[i])
	}
	if ok {
		return nil
	}
	words := strings.Fields(cmd.CommandPath())
	j := 0
	for _, arg := range args {
		if j < len(path) && in(path[j], arg) {
			j++
			continue
		}
		words = append(words, arg)
	}
	return &cliError{err: fmt.Errorf("put flags after the command: %s", cmd.CommandPath()), fix: strings.Join(words, " "), code: exitUsage}
}

// guardUsage makes argument and flag errors usage errors, and gives command
// groups an error for unknown subcommands.
func guardUsage(cmd *cobra.Command) {
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error { return usageError(c, err) })
	if cmd.Args != nil {
		validate := cmd.Args
		cmd.Args = func(c *cobra.Command, args []string) error {
			if err := validate(c, args); err != nil {
				return usageError(c, err)
			}
			return nil
		}
	}
	if cmd.HasSubCommands() && cmd.RunE == nil && cmd.Run == nil && cmd.HasParent() {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError(c, fmt.Errorf("unknown command %q for %q", args[0], c.CommandPath()))
			}
			return c.Help()
		}
	}
	for _, sub := range cmd.Commands() {
		guardUsage(sub)
	}
}

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "tonearm",
		Short: "An agent-driven jukebox: spindle picks the music, Spotify Soloist plays it",
		Long: `tonearm plays music through Spotify Soloist, a headless Spotify Connect
device, and keeps radio stations going from your spindle library. It is
built to be driven by an agent such as Claude.

Start with: tonearm doctor.
Agents: tonearm help agents.`,
		Version:       versionString(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVar(&a.jsonOut, "json", false, "print JSON instead of text")
	root.AddCommand(
		a.doctorCmd(),
		a.daemonCmd(),
		a.playCmd(),
		a.nowCmd(),
		a.queueCmd(),
		a.stationCmd(),
		a.stopCmd(),
		a.historyCmd(),
		a.serviceCmd(),
	)
	root.AddCommand(a.controlCmds()...)
	root.AddCommand(
		a.configCmd(),
		docTopic("agents", "Instructions and playbooks for AI agents driving tonearm (AGENTS.md)", a.docs.Agents),
		docTopic("skill", "A Claude Code skill that points agents at those instructions (SKILL.md)", a.docs.Skill),
	)
	guardUsage(root)
	return root
}

// docTopic is a help topic (tonearm help <name>) that prints text as is.
func docTopic(name, short, text string) *cobra.Command {
	c := &cobra.Command{Use: name, Short: short}
	c.SetHelpFunc(func(c *cobra.Command, _ []string) { io.WriteString(c.OutOrStdout(), text) })
	return c
}

func (a *app) close() {
	if a.db != nil {
		a.db.Close()
		a.db = nil
	}
}

func (a *app) config() (config.Config, error) { return config.Load(a.paths) }

func (a *app) openDB() (*store.DB, error) {
	if a.db != nil {
		return a.db, nil
	}
	db, err := store.Open(a.paths.DBFile())
	if err != nil {
		return nil, err
	}
	db.Now = a.now
	a.db = db
	return db, nil
}

func (a *app) spindle() (spindle.CLI, error) {
	cfg, err := a.config()
	if err != nil {
		return spindle.CLI{}, err
	}
	return spindle.CLI{Path: cfg.SpindlePath}, nil
}

var errChecksFailed = errors.New("some checks failed")
