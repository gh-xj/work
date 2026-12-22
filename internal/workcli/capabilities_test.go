package workcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// capabilitiesPayload runs `work --json capabilities` against a store path
// that does not exist: self-description must not need a store.
func capabilitiesPayload(t *testing.T) map[string]any {
	t.Helper()
	store := filepath.Join(t.TempDir(), "no-such-store")
	r := mustRun(t, store, "--json", "capabilities")
	if _, err := os.Stat(store); !os.IsNotExist(err) {
		t.Fatalf("capabilities touched the store path (stat err = %v)", err)
	}
	return decode(t, r.stdout)
}

func capabilityCommands(t *testing.T, m map[string]any) map[string]map[string]any {
	t.Helper()
	raw, ok := m["commands"].([]any)
	if !ok {
		t.Fatalf("commands = %T, want a list", m["commands"])
	}
	out := map[string]map[string]any{}
	for _, entry := range raw {
		cmd, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("command entry = %T, want an object", entry)
		}
		name, _ := cmd["name"].(string)
		if name == "" {
			t.Fatalf("command without a name: %v", cmd)
		}
		if _, dup := out[name]; dup {
			t.Fatalf("duplicate command %q", name)
		}
		out[name] = cmd
	}
	return out
}

func capabilityNames(t *testing.T, cmd map[string]any, key string) map[string]bool {
	t.Helper()
	raw, ok := cmd[key].([]any)
	if !ok {
		t.Fatalf("%s = %T, want a list", key, cmd[key])
	}
	out := map[string]bool{}
	for _, entry := range raw {
		item, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("%s entry = %T, want an object", key, entry)
		}
		name, _ := item["name"].(string)
		if name == "" {
			t.Fatalf("%s entry without a name: %v", key, item)
		}
		out[name] = true
	}
	return out
}

func TestCapabilitiesJSON(t *testing.T) {
	m := capabilitiesPayload(t)
	if m["schema_version"] != "v2" || m["name"] != "work" {
		t.Fatalf("payload header = %v", m)
	}
	if v, _ := m["version"].(string); v == "" {
		t.Fatalf("version missing: %v", m)
	}
	for _, key := range []string{"commit", "date"} {
		if _, ok := m[key]; !ok {
			t.Fatalf("payload lacks %q: %v", key, m)
		}
	}

	global := capabilityNames(t, m, "global_flags")
	for _, want := range []string{"help", "verbose", "no-color", "json", "store", "actor", "user-config", "version"} {
		if !global[want] {
			t.Errorf("global_flags lacks --%s", want)
		}
	}

	commands := capabilityCommands(t, m)
	wantCommands := []string{
		"setup", "init", "new", "set", "done", "claim", "release", "ask", "answer",
		"ls", "view", "show", "brief", "history", "check", "board", "stores", "migrate",
		"version", "capabilities",
	}
	if len(commands) != len(wantCommands) {
		t.Errorf("commands = %v, want exactly %v", keys(commands), wantCommands)
	}
	for _, want := range wantCommands {
		cmd, ok := commands[want]
		if !ok {
			t.Errorf("commands lacks %q", want)
			continue
		}
		if help, _ := cmd["help"].(string); help == "" {
			t.Errorf("command %q has no help", want)
		}
		// args/flags are always present (possibly empty), never null.
		capabilityNames(t, cmd, "args")
		capabilityNames(t, cmd, "flags")
	}
	// Commands removed in v0.4 must not reappear in self-description.
	for _, gone := range []string{"inbox", "triage", "spaces"} {
		if _, ok := commands[gone]; ok {
			t.Errorf("removed command %q is listed", gone)
		}
	}

	wantFlags := map[string][]string{
		"new":     {"batch"},
		"set":     {"batch", "force"},
		"done":    {"force", "evidence"},
		"claim":   {"for", "force"},
		"release": {"force"},
		"ask":     {"to", "options"},
		"ls":      {"where", "all", "cols", "from"},
		"view":    {"cols"},
		"board":   {"out"},
		"migrate": {"dry-run"},
	}
	for name, wants := range wantFlags {
		flags := capabilityNames(t, commands[name], "flags")
		for _, want := range wants {
			if !flags[want] {
				t.Errorf("%s flags lack --%s (have %v)", name, want, keys(flags))
			}
		}
	}
	// Flags removed in v0.4 must not reappear anywhere. (--evidence came back
	// on done in v0.6 as a plain list append, not the old typed evidence record.)
	for name, cmd := range commands {
		flags := capabilityNames(t, cmd, "flags")
		for _, gone := range []string{"type", "policy", "ttl", "summary"} {
			if flags[gone] {
				t.Errorf("%s lists removed flag --%s", name, gone)
			}
		}
	}
	if flags := capabilityNames(t, commands["version"], "flags"); flags["check"] {
		t.Error("version lists removed flag --check")
	}

	// Spot-check argument shape: done takes a positional result, not flags.
	args := capabilityNames(t, commands["done"], "args")
	if !args["id"] || !args["result"] {
		t.Errorf("done args = %v, want id and result", keys(args))
	}
	// new's title and set's id are optional args: --batch supplies them
	// from stdin instead, so kong must not require them up front.
	for _, c := range []struct{ cmd, arg string }{{"new", "title"}, {"set", "id"}} {
		raw, _ := commands[c.cmd]["args"].([]any)
		found := false
		for _, entry := range raw {
			item, _ := entry.(map[string]any)
			if item["name"] != c.arg {
				continue
			}
			found = true
			if item["required"] != false {
				t.Errorf("%s %s arg: required = %v, want false (optional for --batch)", c.cmd, c.arg, item["required"])
			}
		}
		if !found {
			t.Errorf("%s args lack %q", c.cmd, c.arg)
		}
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestCapabilitiesPlainAndFlagPlacement(t *testing.T) {
	store := filepath.Join(t.TempDir(), "no-such-store")
	plain := mustRun(t, store, "capabilities").stdout
	for _, want := range []string{"capabilities", "claim", "--for", "--json", "--actor"} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain capabilities lacks %q:\n%s", want, plain)
		}
	}
	// The documented spelling puts the global flag after the command.
	after := mustRun(t, store, "capabilities", "--json").stdout
	if decode(t, after)["name"] != "work" {
		t.Fatalf("capabilities --json = %s", after)
	}
}

// The bundled skill must document exactly the surface capabilities reports:
// every real command named as `work <command>`, and none of the commands or
// flags removed in v0.4 presented at all.
func TestSkillDocumentsRealSurface(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "skills", "work-cli", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	skill := string(data)
	for name := range capabilityCommands(t, capabilitiesPayload(t)) {
		if !strings.Contains(skill, "work "+name) {
			t.Errorf("skill does not document `work %s`", name)
		}
	}
	for _, gone := range []string{
		"inbox", "triage", "spaces", "leases",
		"--type", "--policy", "--ttl", "--summary",
		"version --check",
		"the claim never expires", // stale: claim now defaults to 4h
	} {
		if strings.Contains(skill, gone) {
			t.Errorf("skill still mentions removed %q", gone)
		}
	}
	for _, want := range []string{
		"--json", "--actor", "--store",
		"claim", "--for", "ls", "--where", "--cols", "--from",
		"--batch", "4h", "pre_claim_status", "(expired)",
	} {
		if !strings.Contains(skill, want) {
			t.Errorf("skill does not mention %q", want)
		}
	}
}
