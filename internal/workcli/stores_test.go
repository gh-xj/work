package workcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoStores makes repo-a/.work (registers "b") and repo-b/.work side by side.
func twoStores(t *testing.T) (a, b string) {
	t.Helper()
	root := t.TempDir()
	a = filepath.Join(root, "repo-a", ".work")
	b = filepath.Join(root, "repo-b", ".work")
	mustRun(t, a, "init")
	mustRun(t, b, "init")
	writeFile(t, filepath.Join(a, "config.yaml"), "version: 1\nstores:\n  b: ../repo-b/.work\n")
	mustRun(t, b, "new", "Remote task")
	mustRun(t, a, "new", "Local task", "link+=b:W-0001")
	return a, b
}

func TestCrossStoreShowSetAndLinks(t *testing.T) {
	a, b := twoStores(t)

	out := mustRun(t, a, "show", "b:W-0001").stdout
	if !strings.Contains(out, "Remote task") {
		t.Errorf("show b:W-0001 = %s", out)
	}
	mustRun(t, a, "--actor", "me", "set", "b:W-0001", "next=from a")
	raw, _ := os.ReadFile(filepath.Join(b, "items", "W-0001.yaml"))
	if !strings.Contains(string(raw), "next: from a") || !strings.Contains(string(raw), "updated_by: me") {
		t.Errorf("b item not written:\n%s", raw)
	}
	if _, err := os.Stat(filepath.Join(a, "items", "W-0002.yaml")); err == nil {
		t.Error("cross-store set created an item in the wrong store")
	}
	mustRun(t, a, "done", "b:W-0001", "finished remotely")
	var m struct {
		Store string         `json:"store"`
		Item  map[string]any `json:"item"`
	}
	json.Unmarshal([]byte(mustRun(t, b, "--json", "show", "W-0001").stdout), &m)
	if m.Item["status"] != "done" {
		t.Errorf("b item = %v", m.Item)
	}

	// links resolve in check and brief
	if r := mustRun(t, a, "check"); strings.Contains(r.stdout, "warning: ") {
		t.Errorf("check: %s", r.stdout)
	}
	brief := mustRun(t, a, "brief", "W-0001").stdout
	if !strings.Contains(brief, "b:W-0001 — Remote task (done)") {
		t.Errorf("brief did not resolve the link:\n%s", brief)
	}

	// ls --from takes the registered name
	ls := mustRun(t, a, "ls", "-a", "--from", "b", "--cols", "id").stdout
	if !strings.Contains(ls, "b:W-0001") {
		t.Errorf("ls --from b = %s", ls)
	}
}

func TestCrossStoreErrorsAndWarnings(t *testing.T) {
	a, _ := twoStores(t)
	if r := mustFail(t, a, "show", "nope:W-0001"); !strings.Contains(r.stderr, "not registered") {
		t.Errorf("stderr = %q", r.stderr)
	}
	if r := mustFail(t, a, "show", "b:W-0099"); !strings.Contains(r.stderr, "not found") {
		t.Errorf("stderr = %q", r.stderr)
	}
	// dangling and unregistered links are warnings, not errors
	mustRun(t, a, "set", "W-0001", "link+=b:W-0099", "link+=ghost:W-0001", "link+=https://example.test/x:y")
	r := mustRun(t, a, "check")
	if !strings.Contains(r.stdout, "b:W-0099") || !strings.Contains(r.stdout, "ghost:W-0001") || strings.Contains(r.stdout, "example.test") {
		t.Errorf("check = %s", r.stdout)
	}
	if !strings.Contains(r.stdout, "warning: ") || strings.Contains(r.stdout, "error: ") {
		t.Errorf("want warnings only: %s", r.stdout)
	}
}

func TestStoresConfigValidated(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nstores:\n  \"9bad\": ../x\n")
	if r := mustFail(t, store, "ls"); !strings.Contains(r.stderr, "stores.9bad") {
		t.Errorf("stderr = %q", r.stderr)
	}
}

func TestStoresList(t *testing.T) {
	a, b := twoStores(t)
	mustRun(t, b, "new", "Second")
	mustRun(t, b, "done", "W-0002", "ok")
	writeFile(t, filepath.Join(a, "config.yaml"), "version: 1\nstores:\n  b: ../repo-b/.work\n  gone: ../nowhere/.work\n")

	var out struct {
		Stores []struct {
			Name      string         `json:"name"`
			Path      string         `json:"path"`
			Exists    bool           `json:"exists"`
			Items     int            `json:"items"`
			Status    map[string]int `json:"status"`
			UpdatedAt string         `json:"updated_at"`
			Error     string         `json:"error"`
		}
	}
	if err := json.Unmarshal([]byte(mustRun(t, a, "--json", "stores").stdout), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Stores) != 2 || out.Stores[0].Name != "b" || out.Stores[1].Name != "gone" {
		t.Fatalf("stores = %+v", out.Stores)
	}
	b0 := out.Stores[0]
	if !b0.Exists || b0.Items != 2 || b0.Status["ready"] != 1 || b0.Status["done"] != 1 || b0.UpdatedAt == "" || !strings.HasSuffix(b0.Path, "repo-b/.work") {
		t.Errorf("b = %+v", b0)
	}
	if g := out.Stores[1]; g.Exists || g.Error == "" {
		t.Errorf("gone = %+v", g)
	}
	plain := mustRun(t, a, "stores").stdout
	if !strings.Contains(plain, "b\t") || !strings.Contains(plain, "2 items") || !strings.Contains(plain, "ready=1 done=1") || !strings.Contains(plain, "gone\t") {
		t.Errorf("plain = %s", plain)
	}
	// no registry: a hint, exit 0
	c := newStore(t)
	if got := mustRun(t, c, "stores").stdout; !strings.Contains(got, "no stores registered") {
		t.Errorf("empty = %s", got)
	}
}
