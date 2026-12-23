// Package workcli wires the `work` command-line surface.
package workcli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/alecthomas/kong"

	"github.com/gh-xj/work/internal/appctx"
	"github.com/gh-xj/work/internal/cliruntime"
	"github.com/gh-xj/work/internal/log"
	"github.com/gh-xj/work/internal/work"
)

const binaryName = "work"

// Build-time metadata, overridden via -ldflags by the build toolchain.
var (
	appVersion = "dev"
	appCommit  = "none"
	appDate    = "unknown"
)

type CLI struct {
	Verbose     bool             `short:"v" help:"enable debug logs"`
	NoColor     bool             `name:"no-color" help:"disable colorized output"`
	JSON        bool             `help:"emit machine-readable JSON output"`
	Fields      string           `help:"with --json, keep only these item keys, e.g. id,status,deadline (missing keys are null)"`
	Store       string           `help:"path to the work store, used verbatim (default: .work; in a linked git worktree the main worktree's .work)" env:"WORK_STORE"`
	Actor       string           `help:"who is acting; overrides WORK_ACTOR and the saved user actor" env:"WORK_ACTOR"`
	UserConfig  string           `help:"user preference file (default: OS user config directory/work/config.yaml)" env:"WORK_USER_CONFIG"`
	VersionFlag kong.VersionFlag `name:"version" help:"print version and exit"`

	Setup        SetupCmd        `cmd:"" help:"save a default actor for this user without initializing a store"`
	Init         InitCmd         `cmd:"" help:"initialize a work store"`
	New          NewCmd          `cmd:"" aliases:"create" help:"create a work item: work new \"<title>\" [key=value ...], or --batch for JSONL on stdin"`
	Set          SetCmd          `cmd:"" help:"change fields: work set <id> key=value key+=v key-=v ..., or --batch for JSONL on stdin"`
	Done         DoneCmd         `cmd:"" aliases:"finish" help:"mark an item done with a one-line result"`
	Claim        ClaimCmd        `cmd:"" help:"become an item's claimant for 4h by default (fails while someone else holds it)"`
	Release      ReleaseCmd      `cmd:"" help:"give up a claim, restoring the pre-claim status"`
	Ask          AskCmd          `cmd:"" help:"park an item on a question for someone (default: owner)"`
	Answer       AnswerCmd       `cmd:"" help:"answer an item's open question and unblock it"`
	Ls           LsCmd           `cmd:"" aliases:"list" help:"list items, open ones by default"`
	View         ViewCmd         `cmd:"" help:"list a named view from config.yaml (ready, active, blocked, done, all built in)"`
	Show         ShowCmd         `cmd:"" help:"print an item file as it is"`
	Brief        BriefCmd        `cmd:"" help:"print an item with its parents and links, ready to hand to an agent"`
	History      HistoryCmd      `cmd:"" help:"print the logged changes of an item from .work/events.jsonl"`
	Check        CheckCmd        `cmd:"" help:"validate every item against config.yaml"`
	Board        BoardCmd        `cmd:"" help:"render the store as a static HTML board"`
	Stores       StoresCmd       `cmd:"" help:"list the stores registered under stores: in config.yaml, with counts"`
	Migrate      MigrateCmd      `cmd:"" help:"bring an older store to this version"`
	Version      VersionCmd      `cmd:"" help:"print build metadata"`
	Capabilities CapabilitiesCmd `cmd:"" help:"print the command and flag surface (use --json for machine-readable output)"`

	res      *work.Resolution // set by store()
	noWalk   bool             // init: create .work here instead of finding one above
	actorSet bool             // an explicit flag, including --actor=, or WORK_ACTOR
	in       io.Reader
	out      io.Writer
	err      io.Writer
}

func (c *CLI) stdin() io.Reader {
	if c.in != nil {
		return c.in
	}
	return os.Stdin
}

func (c *CLI) stdout() io.Writer {
	if c.out != nil {
		return c.out
	}
	return os.Stdout
}

func (c *CLI) stderr() io.Writer {
	if c.err != nil {
		return c.err
	}
	return os.Stderr
}

// store resolves the store once: --store/$WORK_STORE verbatim, else through
// git (see work.ResolveStore). A redirect to another worktree's store is
// announced on stderr. It also sets c.Store to the path chosen.
func (c *CLI) store() *work.Store {
	if c.res == nil {
		cwd, _ := os.Getwd()
		r := work.ResolveStoreFrom(cwd, c.Store, !c.noWalk)
		c.res = &r
		c.Store = r.Path
		if r.Redirected() {
			fmt.Fprintf(c.stderr(), "work: store %s (shared by %d worktrees)\n", r.Path, r.Worktrees)
		}
	}
	return work.New(c.Store)
}

func (c *CLI) write(assign []string) work.Write {
	return work.Write{Assign: assign, Actor: c.Actor}
}

func (c *CLI) emit(payload map[string]any) error {
	payload["schema_version"] = "v2"
	if c.res != nil {
		payload["store_resolution"] = c.res
	}
	enc := json.NewEncoder(c.stdout())
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(payload)
}

// reportBad prints files that failed to load and turns them into exit 1.
func (c *CLI) reportBad(bad []work.LoadError) error {
	if len(bad) == 0 {
		return nil
	}
	for _, b := range bad {
		fmt.Fprintf(c.stderr(), "work: skipped %s\n", b.Error())
	}
	return appctx.NewExitError(appctx.ExitError, "")
}

// Execute runs the CLI with process arguments.
func Execute(args []string) int {
	return execWriters(args, os.Stdout, os.Stderr)
}

func execWriters(args []string, stdout, stderr io.Writer) int {
	return execWritersIn(args, os.Stdin, stdout, stderr)
}

func execWritersIn(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cli := CLI{in: stdin, out: stdout, err: stderr}
	return cliruntime.Execute(cliruntime.Options{
		Meta: cliruntime.Meta{
			Name:        binaryName,
			Description: "local-first work tracker: one YAML file per item in .work/items",
			Version:     effectiveAppVersion(),
			Commit:      appCommit,
			Date:        appDate,
		},
		Root:   &cli,
		Args:   args,
		Stdout: stdout,
		Stderr: stderr,
		BeforeRun: func(ctx *kong.Context) error {
			log.Setup(log.Options{Verbose: cli.Verbose, NoColor: cli.NoColor, Writer: stderr})
			return cli.prepareActor(ctx)
		},
	})
}

func effectiveAppVersion() string {
	if appVersion != "dev" && appVersion != "" {
		return appVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "")
	}
	return appVersion
}

type VersionCmd struct{}

func (c *VersionCmd) Run(g *CLI) error {
	if g.JSON {
		return g.emit(map[string]any{"name": binaryName, "version": effectiveAppVersion(), "commit": appCommit, "date": appDate})
	}
	_, err := fmt.Fprintf(g.stdout(), "%s %s (%s, %s)\n", binaryName, effectiveAppVersion(), appCommit, appDate)
	return err
}
