package workcli

import (
	"fmt"
	"os"

	"github.com/gh-xj/work/internal/appctx"
	"github.com/gh-xj/work/internal/work"
)

type BoardCmd struct {
	Out   string `short:"o" help:"write the HTML here (default: board.out in config.yaml, relative to the store, else board.html); - for stdout"`
	Check bool   `help:"write nothing; exit 1 when the board file is older than the latest item or event write, or missing"`
}

func boardPath(st *work.Store, cfg work.Config) string { return st.BoardPath(cfg) }

// refreshBoard re-renders the board after a write when board.auto is set.
// A failure is reported but does not fail the write that already happened.
func (g *CLI) refreshBoard() { g.refreshBoardOf(g.store()) }

// refreshBoardOf is refreshBoard for the store a command wrote to, which is
// not this one when the id said name:W-NNNN.
func (g *CLI) refreshBoardOf(st *work.Store) {
	cfg, err := st.Config()
	if err != nil || !cfg.Board.Auto {
		return
	}
	err = cfg.StageError()
	if err == nil {
		_, _, err = st.WriteBoard(cfg, boardPath(st, cfg))
	}
	if err != nil {
		fmt.Fprintf(g.stderr(), "work: board not refreshed: %v\n", err)
	}
}

func (c *BoardCmd) Run(g *CLI) error {
	st := g.store()
	cfg, err := st.Config()
	if err != nil {
		return err
	}
	if err := cfg.StageError(); err != nil {
		return err
	}
	if c.Check {
		items, bad, err := st.Items()
		if err != nil {
			return err
		}
		msg := st.BoardStale(cfg, items)
		if msg == "" {
			if _, err := os.Stat(boardPath(st, cfg)); err != nil {
				msg = fmt.Sprintf("board %s does not exist: run work board", boardPath(st, cfg))
			}
		}
		if g.JSON {
			if err := g.emit(map[string]any{"store": g.Store, "board": boardPath(st, cfg), "stale": msg != "", "message": msg}); err != nil {
				return err
			}
		} else if msg != "" {
			fmt.Fprintln(g.stdout(), msg)
		}
		if msg != "" {
			return appctx.NewExitError(appctx.ExitError, "")
		}
		return g.reportBad(bad)
	}
	out := c.Out
	if out == "" {
		out = boardPath(st, cfg)
	}
	if out == "-" {
		items, _, err := st.Items()
		if err != nil {
			return err
		}
		_, err = g.stdout().Write(work.RenderBoard(cfg, items, st.Now()))
		return err
	}
	drawn, bad, err := st.WriteBoard(cfg, out)
	if err != nil {
		return err
	}
	if g.JSON {
		if err := g.emit(map[string]any{"store": g.Store, "board": out, "items": drawn}); err != nil {
			return err
		}
		return g.reportBad(bad)
	}
	fmt.Fprintln(g.stdout(), out)
	return g.reportBad(bad)
}
