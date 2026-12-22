package workcli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/alecthomas/kong"
	"gopkg.in/yaml.v3"
)

// userConfigPath is independent of the store and the checkout. Explicit paths
// are used verbatim, just like --store. No user preference is required.
func (c *CLI) userConfigPath() (string, error) {
	if c.UserConfig != "" {
		return c.UserConfig, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "work", "config.yaml"), nil
}

func validUserActor(actor string) error {
	if strings.TrimSpace(actor) == "" || strings.ContainsFunc(actor, unicode.IsControl) {
		return fmt.Errorf("user actor must be a non-empty, single-line string without control characters")
	}
	return nil
}

// readUserActor accepts unknown preferences but requires actor to be a string.
// It never rewrites the file, so comments and other tools' keys survive setup.
func readUserActor(path string) (actor string, exists bool, err error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("user config %s: %w", path, err)
	}
	var cfg struct {
		Actor yaml.Node `yaml:"actor"`
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return "", true, fmt.Errorf("user config %s: %w", path, err)
	}
	if cfg.Actor.Kind == 0 {
		return "", true, nil
	}
	if cfg.Actor.Kind != yaml.ScalarNode || cfg.Actor.Tag != "!!str" {
		return "", true, fmt.Errorf("user config %s: actor must be a string", path)
	}
	if err := validUserActor(cfg.Actor.Value); err != nil {
		return "", true, fmt.Errorf("user config %s: %w", path, err)
	}
	return cfg.Actor.Value, true, nil
}

// prepareActor only reads preferences for commands that use an actor. Explicit
// flags (including --actor=) and non-empty WORK_ACTOR always win; unconfigured
// users keep the historical empty actor. Setup handles its own file inspection.
func (c *CLI) prepareActor(ctx *kong.Context) error {
	c.actorSet = c.Actor != ""
	for _, p := range ctx.Path {
		if p.Flag != nil && p.Flag.Name == "actor" && !p.Resolved {
			c.actorSet = true
		}
	}
	command := strings.Fields(ctx.Command())
	if len(command) == 0 {
		return nil
	}
	switch command[0] {
	case "new", "set", "done", "claim", "release", "ask", "answer":
	default:
		return nil
	}
	if c.actorSet {
		return nil
	}
	path, err := c.userConfigPath()
	if err != nil {
		// A missing OS config directory must not break unconfigured users.
		return nil
	}
	actor, _, err := readUserActor(path)
	if err != nil {
		return err
	}
	c.Actor = actor
	return nil
}

type SetupCmd struct{}

func (c *SetupCmd) Run(g *CLI) error {
	path, err := g.userConfigPath()
	if err != nil {
		return fmt.Errorf("user config directory: %w (use --user-config PATH)", err)
	}
	saved, exists, err := readUserActor(path)
	if err != nil {
		return err
	}
	actor := g.Actor
	if !g.actorSet {
		actor = saved
	}
	if err := validUserActor(actor); err != nil {
		return fmt.Errorf("setup needs an actor: use --actor NAME or WORK_ACTOR; %w", err)
	}
	if exists {
		if saved != actor {
			return fmt.Errorf("user config %s already exists; edit its actor explicitly or choose --user-config PATH (left unchanged)", path)
		}
	} else {
		body, err := yaml.Marshal(struct {
			Actor string `yaml:"actor"`
		}{Actor: actor})
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		// Publish a complete 0600 file atomically without replacing anything,
		// even if another setup creates the destination after our inspection.
		f, err := os.CreateTemp(filepath.Dir(path), ".work-user-*.tmp")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, writeErr := f.Write(body)
		if writeErr == nil {
			writeErr = f.Sync()
		}
		closeErr := f.Close()
		if writeErr != nil {
			return fmt.Errorf("write user config %s: %w", path, writeErr)
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Link(f.Name(), path); err != nil {
			return fmt.Errorf("create user config %s (no existing file replaced): %w", path, err)
		}
	}
	if g.JSON {
		return g.emit(map[string]any{"user_config": path, "actor": actor, "created": !exists})
	}
	_, err = fmt.Fprintf(g.stdout(), "user config %s (actor %s, created: %t)\n", path, actor, !exists)
	return err
}
