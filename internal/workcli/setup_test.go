package workcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The CLI suite must never inherit a real developer's saved actor. Individual
// onboarding tests opt into their own isolated home/config below.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "work-cli-tests-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	if err := os.Setenv("WORK_USER_CONFIG", filepath.Join(dir, "missing.yaml")); err != nil {
		panic(err)
	}
	m.Run()
}

func isolatedUser(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", filepath.Join(t.TempDir(), "developer home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "user config"))
	t.Setenv("WORK_USER_CONFIG", "")
	t.Setenv("WORK_ACTOR", "")
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "work", "config.yaml")
}

func TestSetupTwoDevelopers(t *testing.T) {
	for _, actor := range []string{"alice", "bob@laptop"} {
		t.Run(actor, func(t *testing.T) {
			path := isolatedUser(t)
			store := filepath.Join(t.TempDir(), "project", ".work")
			m := decode(t, mustRun(t, store, "setup", "--actor", actor, "--json").stdout)
			if m["schema_version"] != "v2" || m["user_config"] != path || m["actor"] != actor || m["created"] != true {
				t.Fatalf("setup = %v", m)
			}
			if _, err := os.Stat(store); !os.IsNotExist(err) {
				t.Fatalf("setup touched store: %v", err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("config permissions: %v, %v", info, err)
			}
			body := readFile(t, path)
			m = decode(t, mustRun(t, store, "setup", "--json").stdout)
			if m["created"] != false || readFile(t, path) != body {
				t.Fatal("repeated setup changed config")
			}
			mustRun(t, store, "init")
			mustRun(t, store, "new", "Portable onboarding")
			mustRun(t, store, "claim", "W-0001")
			it := showItem(t, store, "W-0001")
			if it["updated_by"] != actor || it["claimant"] != actor {
				t.Fatalf("saved actor not used: %v", it)
			}
			mustRun(t, store, "release", "W-0001")
			mustRun(t, store, "check")
		})
	}
}

func TestSetupUnconfiguredBehaviorAndMissingIdentity(t *testing.T) {
	path := isolatedUser(t)
	store := newStore(t)
	r := mustFail(t, store, "setup")
	if r.code != 1 || !strings.Contains(r.stderr, "setup needs an actor") {
		t.Fatalf("missing actor: %+v", r)
	}
	mustRun(t, store, "new", "No actor remains supported")
	if it := showItem(t, store, "W-0001"); it["updated_by"] != nil {
		t.Fatalf("unconfigured actor changed: %v", it)
	}
	r = mustFail(t, store, "claim", "W-0001")
	if !strings.Contains(r.stderr, "claim needs an actor") {
		t.Fatalf("missing claim actor: %+v", r)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("failed setup or ordinary command created config: %v", err)
	}
}

func TestSetupPreservesExistingSettingsAndStore(t *testing.T) {
	path := isolatedUser(t)
	body := "# existing preference\nactor: 'alice' # leave quoting alone\neditor: custom\n"
	writeFile(t, path, body)
	store := newStore(t)
	cfgPath := filepath.Join(store, "config.yaml")
	cfg := "version: 1\n# original-style project config\nviews:\n  mine: [claimant=alice]\n"
	writeFile(t, cfgPath, cfg)
	mustRun(t, store, "--actor", "alice", "new", "Existing item")
	mustRun(t, store, "--actor", "alice", "claim", "W-0001")
	itemPath := filepath.Join(store, "items", "W-0001.yaml")
	item := readFile(t, itemPath)
	eventsPath := filepath.Join(store, "events.jsonl")
	events := readFile(t, eventsPath)
	mustRun(t, store, "setup")
	mustRun(t, store, "setup", "--actor", "alice")
	r := mustFail(t, store, "setup", "--actor", "bob")
	if !strings.Contains(r.stderr, "left unchanged") {
		t.Fatalf("conflicting setup: %+v", r)
	}
	mustFail(t, store, "setup", "--actor=")
	if readFile(t, path) != body || readFile(t, cfgPath) != cfg || readFile(t, itemPath) != item || readFile(t, eventsPath) != events {
		t.Fatal("setup changed an existing preference, store, claim or event")
	}
}

func TestUserActorPrecedenceAndExplicitEmpty(t *testing.T) {
	path := isolatedUser(t)
	writeFile(t, path, "actor: saved\n")
	store := newStore(t)
	t.Setenv("WORK_ACTOR", "environment")
	mustRun(t, store, "new", "Environment")
	mustRun(t, store, "new", "Explicit", "--actor", "flag")
	mustRun(t, store, "--actor=", "new", "Empty")
	for id, actor := range map[string]any{"W-0001": "environment", "W-0002": "flag", "W-0003": nil} {
		if it := showItem(t, store, id); it["updated_by"] != actor {
			t.Fatalf("%s precedence: %v", id, it)
		}
	}
	t.Setenv("WORK_ACTOR", "")
	mustRun(t, store, "new", "Saved")
	if it := showItem(t, store, "W-0004"); it["updated_by"] != "saved" {
		t.Fatalf("saved precedence: %v", it)
	}
	if readFile(t, path) != "actor: saved\n" {
		t.Fatal("override changed saved preference")
	}
}

func TestSetupAlternateConfigAndCheckout(t *testing.T) {
	defaultPath := isolatedUser(t)
	dir := t.TempDir()
	t.Chdir(dir)
	envPath := filepath.Join(t.TempDir(), "environment", "preferences.yaml")
	flagPath := filepath.Join(t.TempDir(), "explicit directory", "preferences.yaml")
	t.Setenv("WORK_USER_CONFIG", envPath)
	t.Setenv("WORK_ACTOR", "environment")
	store := filepath.Join(dir, ".work")
	mustRun(t, store, "setup")
	mustRun(t, store, "setup", "--user-config", flagPath, "--actor", "flag")
	mustRun(t, store, "init")
	t.Setenv("WORK_ACTOR", "")
	mustRun(t, store, "new", "Environment config")
	mustRun(t, store, "--user-config", flagPath, "new", "Flag config")
	if showItem(t, store, "W-0001")["updated_by"] != "environment" || showItem(t, store, "W-0002")["updated_by"] != "flag" {
		t.Fatal("alternate config precedence failed")
	}
	if _, err := os.Stat(defaultPath); !os.IsNotExist(err) {
		t.Fatalf("explicit config touched default path: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(flagPath))
	if err != nil || len(entries) != 1 {
		t.Fatalf("setup left temp files: %v, %v", entries, err)
	}
}

func TestSetupRejectsInvalidValuesWithoutWriting(t *testing.T) {
	for _, actor := range []string{"", "   ", "alice\nbob", "alice\x00", "alice\t"} {
		t.Run(actor, func(t *testing.T) {
			path := isolatedUser(t)
			mustFail(t, "unused", "setup", "--actor", actor)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("invalid actor wrote config: %v", err)
			}
		})
	}
	for _, body := range []string{"actor: [alice]\n", "actor: 42\n", "actor: null\n", "actor: ''\n", "actor: alice\nactor: bob\n", "actor: [broken\n", "editor: custom\n"} {
		t.Run(body, func(t *testing.T) {
			path := isolatedUser(t)
			writeFile(t, path, body)
			mustFail(t, "unused", "setup", "--actor", "alice")
			if readFile(t, path) != body {
				t.Fatal("invalid or unrelated config overwritten")
			}
		})
	}
}

func TestUserConfigErrorDoesNotBlockExplicitActorOrReadOnlyCommands(t *testing.T) {
	path := isolatedUser(t)
	store := newStore(t)
	writeFile(t, path, "actor: [broken\n")
	r := mustFail(t, store, "new", "Should not write")
	if r.code != 1 || !strings.Contains(r.stderr, "user config") {
		t.Fatalf("invalid user config: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(store, "items", "W-0001.yaml")); !os.IsNotExist(err) {
		t.Fatalf("invalid config allowed write: %v", err)
	}
	mustRun(t, store, "--actor", "explicit", "new", "Override")
	for _, args := range [][]string{{"version"}, {"capabilities", "--json"}, {"init"}, {"ls"}, {"show", "W-0001"}, {"check"}} {
		mustRun(t, store, args...)
	}
}

func TestSetupMissingHomeWithExplicitConfig(t *testing.T) {
	isolatedUser(t)
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	store := filepath.Join(t.TempDir(), ".work")
	mustFail(t, store, "setup", "--actor", "alice")
	path := filepath.Join(t.TempDir(), "preferences.yaml")
	mustRun(t, store, "setup", "--user-config", path, "--actor", "alice")
}
