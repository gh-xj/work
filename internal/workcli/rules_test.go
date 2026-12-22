package workcli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRuleSeverityWarn(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), `version: 1
rules:
  - when: [status=done]
    require: [evidence!=]
    message: done needs evidence
    severity: warn
  - when: [status=active]
    require: [claimant!=]
    message: active needs a claim
`)
	mustRun(t, store, "new", "a")
	mustRun(t, store, "done", "W-0001", "finished") // warn rule does not block the write
	out := mustRun(t, store, "check").stdout
	if !strings.Contains(out, "warning: W-0001: done needs evidence") || !strings.Contains(out, "(1 warnings)") {
		t.Errorf("check = %s", out)
	}
	// an error rule (the default) still blocks the write
	mustRun(t, store, "new", "b")
	if r := run(t, store, "set", "W-0002", "status=active"); r.code == 0 {
		t.Error("error rule did not block the write")
	}
}

func TestRuleSeverityInvalid(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nrules:\n  - when: [status=done]\n    require: [evidence!=]\n    severity: fatal\n")
	if r := run(t, store, "check"); r.code == 0 || !strings.Contains(r.stderr, "severity") {
		t.Errorf("check = %+v", r)
	}
}

func TestNewerSchemaFailsClearly(t *testing.T) {
	store := newStore(t)
	mustRun(t, store, "new", "a")
	mustRun(t, store, "check")

	// an item from a newer work: check reports it, writes refuse it
	item := filepath.Join(store, "items", "W-0001.yaml")
	raw := readFile(t, item)
	writeFile(t, item, strings.Replace(raw, "schema_version: 1", "schema_version: 2", 1))
	if r := run(t, store, "check"); r.code == 0 || !strings.Contains(r.stdout, "newer than this work supports") {
		t.Errorf("check = %+v", r)
	}
	if r := run(t, store, "set", "W-0001", "next=x"); r.code == 0 || !strings.Contains(r.stderr, "upgrade work") {
		t.Errorf("set = %+v", r)
	}
	writeFile(t, item, raw)

	// a config from a newer work only warns: hand-written configs say version: 2
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 2\n")
	if r := run(t, store, "check"); r.code != 0 || !strings.Contains(r.stdout, "warning: ") || !strings.Contains(r.stdout, "version 2 is newer") {
		t.Errorf("check = %+v", r)
	}
	mustRun(t, store, "ls")
	// version absent or 1 keeps working
	writeFile(t, filepath.Join(store, "config.yaml"), "fields: {}\n")
	mustRun(t, store, "check")
}
