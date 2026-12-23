package workcli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests run the CLI inside real git repositories and linked worktrees
// and change the working directory, so none of them is parallel.

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// repoWithWorktrees returns the real path of a repo and of n linked worktrees.
func repoWithWorktrees(t *testing.T, n int) (string, []string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	var wts []string
	for i := 0; i < n; i++ {
		wt := filepath.Join(base, "wt"+string(rune('a'+i)))
		git(t, repo, "worktree", "add", "-q", "-b", "b"+string(rune('a'+i)), wt)
		wts = append(wts, wt)
	}
	return repo, wts
}

// inDir runs work in dir with no --store flag.
func inDir(t *testing.T, dir string, env map[string]string, args ...string) result {
	t.Helper()
	t.Setenv("WORK_STORE", "")
	for k, v := range env {
		t.Setenv(k, v)
	}
	t.Chdir(dir)
	var out, errb bytes.Buffer
	code := execWriters(args, &out, &errb)
	return result{code: code, stdout: out.String(), stderr: errb.String()}
}

func okIn(t *testing.T, dir string, args ...string) result {
	t.Helper()
	r := inDir(t, dir, nil, args...)
	if r.code != 0 {
		t.Fatalf("work %s in %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), dir, r.code, r.stdout, r.stderr)
	}
	return r
}

func TestWorktreesShareTheMainStore(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 2)
	a, b := wts[0], wts[1]

	r := okIn(t, repo, "init")
	if r.stderr != "" {
		t.Fatalf("main worktree prints nothing on stderr, got %q", r.stderr)
	}
	okIn(t, a, "new", "from a")
	r = okIn(t, b, "ls")
	if !strings.Contains(r.stdout, "from a") {
		t.Fatalf("worktree b does not see a's item:\n%s", r.stdout)
	}
	want := "work: store " + filepath.Join(repo, ".work") + " (shared by 3 worktrees)\n"
	if r.stderr != want {
		t.Fatalf("stderr = %q, want %q", r.stderr, want)
	}
	for _, wt := range wts {
		if _, err := os.Stat(filepath.Join(wt, ".work")); err == nil {
			t.Fatalf("%s grew its own .work", wt)
		}
	}
	// A subdirectory of a linked worktree resolves the same way.
	sub := filepath.Join(b, "x", "y")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := okIn(t, sub, "ls").stdout; !strings.Contains(got, "from a") {
		t.Fatalf("subdir of b: %s", got)
	}
}

func TestClaimCrossesWorktrees(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 2)
	okIn(t, repo, "init")
	okIn(t, wts[0], "new", "shared task")
	okIn(t, wts[0], "--actor", "alice", "claim", "W-0001")

	r := inDir(t, wts[1], nil, "--actor", "bob", "set", "W-0001", "priority=P1")
	if r.code == 0 || !strings.Contains(r.stderr, "alice") {
		t.Fatalf("bob's set in b should fail on alice's claim: code=%d stderr=%s", r.code, r.stderr)
	}
	okIn(t, wts[0], "--actor", "alice", "release", "W-0001")
	okIn(t, wts[1], "--actor", "bob", "set", "W-0001", "priority=P1")
}

func TestInitInLinkedWorktreeCreatesNothingThere(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 1)
	r := okIn(t, wts[0], "init")
	main := filepath.Join(repo, ".work")
	if !strings.Contains(r.stdout, main) || !strings.Contains(r.stderr, main) {
		t.Fatalf("init should name %s\nstdout: %s\nstderr: %s", main, r.stdout, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(main, "config.yaml")); err != nil {
		t.Fatalf("main store not initialized: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wts[0], ".work")); err == nil {
		t.Fatal("init created .work in the linked worktree")
	}
}

func TestJSONCarriesStoreResolution(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 1)
	okIn(t, repo, "init")
	m := decode(t, okIn(t, wts[0], "--json", "ls").stdout)
	if m["store"] != filepath.Join(repo, ".work") || m["schema_version"] != "v2" {
		t.Fatalf("existing keys changed: %v", m)
	}
	res, _ := m["store_resolution"].(map[string]any)
	if res["source"] != "shared" || res["path"] != filepath.Join(repo, ".work") || res["main_worktree"] != repo || res["worktrees"] != float64(2) {
		t.Fatalf("store_resolution = %v", res)
	}
	m = decode(t, okIn(t, repo, "--json", "ls").stdout)
	if res, _ := m["store_resolution"].(map[string]any); res["source"] != "local" || res["reason"] != "main worktree" {
		t.Fatalf("main worktree resolution = %v", res)
	}
}

func TestNonGitAndExplicitStoreKeepOldBehaviour(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	r := inDir(t, dir, nil, "init")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("init: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, ".work", "config.yaml")); err != nil {
		t.Fatal(err)
	}
	m := decode(t, okIn(t, dir, "--json", "ls").stdout)
	if m["store"] != ".work" {
		t.Fatalf("store = %v, want .work", m["store"])
	}
	if res, _ := m["store_resolution"].(map[string]any); res["reason"] != "not a git repository" {
		t.Fatalf("resolution = %v", res)
	}

	// --store and $WORK_STORE bypass git, even in a linked worktree.
	repo, wts := repoWithWorktrees(t, 1)
	okIn(t, repo, "init")
	other := filepath.Join(t.TempDir(), "s", ".work")
	mustRun(t, other, "init")
	mustRun(t, other, "new", "elsewhere")
	r = inDir(t, wts[0], map[string]string{"WORK_STORE": other}, "ls")
	if r.code != 0 || !strings.Contains(r.stdout, "elsewhere") || r.stderr != "" {
		t.Fatalf("WORK_STORE not verbatim: %+v", r)
	}
	r = inDir(t, wts[0], nil, "--store", other, "ls")
	if !strings.Contains(r.stdout, "elsewhere") || r.stderr != "" {
		t.Fatalf("--store not verbatim: %+v", r)
	}
}

func TestStoreScopeWorktreeRestoresPerCheckoutStores(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 1)
	okIn(t, repo, "init")
	okIn(t, repo, "new", "in main")

	// Own config in the linked worktree wins.
	writeFile(t, filepath.Join(wts[0], ".work", "config.yaml"), "version: 1\nstore_scope: worktree\n")
	r := okIn(t, wts[0], "ls")
	if r.stderr != "" || strings.Contains(r.stdout, "in main") {
		t.Fatalf("worktree scope should use the checkout's own store: %+v", r)
	}
	okIn(t, wts[0], "init")
	okIn(t, wts[0], "new", "only here")
	if _, err := os.Stat(filepath.Join(wts[0], ".work", "items", "W-0001.yaml")); err != nil {
		t.Fatal(err)
	}
	if got := okIn(t, repo, "ls").stdout; strings.Contains(got, "only here") {
		t.Fatalf("main store saw the worktree's item: %s", got)
	}
	// check does not call a deliberate per-checkout store a fork.
	okIn(t, wts[0], "check")
	os.RemoveAll(filepath.Join(wts[0], ".work"))

	// With no local config, the main store's setting applies.
	writeFile(t, filepath.Join(repo, ".work", "config.yaml"), "version: 1\nstore_scope: worktree\n")
	if r := okIn(t, wts[0], "init"); r.stderr != "" {
		t.Fatalf("init under worktree scope: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(wts[0], ".work", "config.yaml")); err != nil {
		t.Fatalf("worktree scope: init should create the checkout's own store: %v", err)
	}

	// Explicit store_scope: repo and config without the key both share.
	writeFile(t, filepath.Join(repo, ".work", "config.yaml"), "version: 1\nstore_scope: repo\n")
	os.RemoveAll(filepath.Join(wts[0], ".work"))
	if r := okIn(t, wts[0], "ls"); !strings.Contains(r.stderr, "shared by 2 worktrees") {
		t.Fatalf("scope repo: %+v", r)
	}
}

func TestInvalidStoreScopeIsRejected(t *testing.T) {
	store := newStore(t)
	writeFile(t, filepath.Join(store, "config.yaml"), "version: 1\nstore_scope: galaxy\n")
	r := mustFail(t, store, "ls")
	if !strings.Contains(r.stderr, "store_scope") {
		t.Fatalf("stderr = %s", r.stderr)
	}
}

func TestCheckFailsOnForkedWorktreeStore(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 1)
	okIn(t, repo, "init")
	okIn(t, repo, "new", "shared one") // W-0001
	okIn(t, wts[0], "check")

	// A pre-v0.7 copy: W-0001 also exists, W-0002 and W-0003 only here.
	own := filepath.Join(wts[0], ".work")
	for _, id := range []string{"W-0001", "W-0002", "W-0003"} {
		writeFile(t, filepath.Join(own, "items", id+".yaml"), "schema_version: 1\nid: "+id+"\ntitle: t "+id+"\nstatus: ready\ncreated_at: 2026-01-01T00:00:00Z\nupdated_at: 2026-01-01T00:00:00Z\n")
	}
	r := inDir(t, wts[0], nil, "check")
	if r.code == 0 {
		t.Fatalf("check should fail on a forked store:\n%s", r.stdout)
	}
	if !strings.Contains(r.stdout, "W-0002, W-0003") || strings.Contains(r.stdout, "W-0001,") || !strings.Contains(r.stdout, "forked") {
		t.Fatalf("check output:\n%s", r.stdout)
	}
	// The main worktree's own check is unaffected.
	okIn(t, repo, "check")
}

func TestCheckWarnsOnStaleWorktreeStoreCopy(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 1)
	okIn(t, repo, "init")
	okIn(t, repo, "new", "shared one") // W-0001
	okIn(t, wts[0], "check")

	// A stale copy: W-0001 also exists in the shared store, so nothing is
	// missing, but the worktree still carries its own .work/items.
	own := filepath.Join(wts[0], ".work")
	writeFile(t, filepath.Join(own, "items", "W-0001.yaml"), "schema_version: 1\nid: W-0001\ntitle: stale copy\nstatus: ready\ncreated_at: 2026-01-01T00:00:00Z\nupdated_at: 2026-01-01T00:00:00Z\n")
	r := okIn(t, wts[0], "check")
	if !strings.Contains(r.stdout, "warning") || !strings.Contains(r.stdout, "stale store copy") {
		t.Fatalf("check should warn about the stale copy:\n%s", r.stdout)
	}
	r = okIn(t, wts[0], "check", "--json")
	if !strings.Contains(r.stdout, `"ok": true`) || !strings.Contains(r.stdout, `"warning": true`) {
		t.Fatalf("check --json output:\n%s", r.stdout)
	}
	// The main worktree's own check is unaffected.
	r = okIn(t, repo, "check")
	if strings.Contains(r.stdout, "stale store copy") {
		t.Fatalf("main worktree check should not warn:\n%s", r.stdout)
	}
}

func TestRemovingAWorktreeLeavesTheStore(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 1)
	okIn(t, repo, "init")
	okIn(t, wts[0], "new", "survivor")
	git(t, repo, "worktree", "remove", "--force", wts[0])
	if got := okIn(t, repo, "ls").stdout; !strings.Contains(got, "survivor") {
		t.Fatalf("item lost: %s", got)
	}
}

func TestDefaultGitignoreCoversStoreArtifacts(t *testing.T) {
	repo, _ := repoWithWorktrees(t, 0)
	okIn(t, repo, "init")
	okIn(t, repo, "new", "x") // creates .lock, .W-0001.id
	for _, name := range []string{".lock", ".W-0001.id", ".W-0001.yaml.123.tmp", ".config.yaml.9.tmp", "board.html"} {
		rel := filepath.Join(".work", name)
		if name[0] == '.' && strings.HasSuffix(name, ".id") {
			rel = filepath.Join(".work", "items", name)
		}
		if out, err := exec.Command("git", "-C", repo, "check-ignore", "-q", rel).CombinedOutput(); err != nil {
			t.Errorf("%s is not ignored: %v %s", rel, err, out)
		}
	}
	if out := git(t, repo, "status", "--porcelain", "--ignored=no"); strings.Contains(out, ".lock") || strings.Contains(out, ".tmp") {
		t.Errorf("artifacts show as untracked:\n%s", out)
	}
}

func TestUpwardStoreLookup(t *testing.T) {
	repo, wts := repoWithWorktrees(t, 1)
	if r := inDir(t, repo, nil, "init"); r.code != 0 {
		t.Fatalf("init: %s", r.stderr)
	}
	inDir(t, repo, nil, "new", "one")
	sub := filepath.Join(repo, ".agents", "skills")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	top, sr := inDir(t, repo, nil, "ls"), inDir(t, sub, nil, "ls")
	if sr.code != 0 || sr.stdout != top.stdout || sr.stderr != "" {
		t.Fatalf("subdir ls: code %d out %q err %q, want %q", sr.code, sr.stdout, sr.stderr, top.stdout)
	}
	// linked worktree + subdirectory still reaches the main store
	wsub := filepath.Join(wts[0], "deep", "er")
	if err := os.MkdirAll(wsub, 0o755); err != nil {
		t.Fatal(err)
	}
	if r := inDir(t, wsub, nil, "ls"); r.code != 0 || !strings.Contains(r.stdout, "one") {
		t.Fatalf("worktree subdir ls: %d %q %q", r.code, r.stdout, r.stderr)
	}
	// --store is verbatim and wins
	if r := inDir(t, sub, nil, "--store", filepath.Join(sub, ".work"), "ls"); r.code == 0 {
		t.Fatalf("explicit --store should not walk up")
	}
	// init in a subdirectory creates .work there
	if r := inDir(t, sub, nil, "init"); r.code != 0 {
		t.Fatalf("init in sub: %s", r.stderr)
	}
	if _, err := os.Stat(filepath.Join(sub, ".work", "config.yaml")); err != nil {
		t.Fatalf("init did not create a store in cwd: %v", err)
	}
}

func TestUpwardLookupStopsAtGitRoot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base, _ := filepath.EvalSymlinks(t.TempDir())
	if r := inDir(t, base, nil, "init"); r.code != 0 {
		t.Fatalf("init: %s", r.stderr)
	}
	nested := filepath.Join(base, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, nested, "init", "-q", "-b", "main")
	inner := filepath.Join(nested, "x")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	r := inDir(t, inner, nil, "ls")
	if r.code == 0 || !strings.Contains(r.stderr, "not initialized") {
		t.Fatalf("expected not initialized, got %d %q", r.code, r.stderr)
	}
	// outside the nested repo the ancestor store is found
	plain := filepath.Join(base, "plain")
	os.MkdirAll(plain, 0o755)
	if r := inDir(t, plain, nil, "ls"); r.code != 0 {
		t.Fatalf("plain subdir: %d %q", r.code, r.stderr)
	}
}

func TestSeparateGitDirFindsMainThroughCoreWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, wt := filepath.Join(base, "repo"), filepath.Join(base, "wt")
	git(t, base, "init", "-q", "-b", "main", "--separate-git-dir", filepath.Join(base, "repo.git"), repo)
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	git(t, repo, "worktree", "add", "-q", "-b", "side", wt)
	okIn(t, repo, "init")
	okIn(t, repo, "new", "shared item")

	// git records no path back to the main checkout: fail, do not fork.
	if r := inDir(t, wt, nil, "ls"); r.code == 0 {
		t.Fatalf("ls without core.worktree: exit 0\n%s", r.stdout)
	}
	git(t, repo, "config", "core.worktree", repo)
	if r := okIn(t, wt, "ls"); !strings.Contains(r.stdout, "shared item") {
		t.Fatalf("ls from linked worktree: %s", r.stdout)
	}
	if r := okIn(t, repo, "ls"); !strings.Contains(r.stdout, "shared item") {
		t.Fatalf("ls from main worktree: %s", r.stdout)
	}
}
