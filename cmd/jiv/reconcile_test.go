package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestForgeReconcileCLI drives a real admission, then loses its projection
// the two ways a hosted deployment can: the local durable ref rewound, and a
// remote (a bare repository standing in for an Artifacts repo) that never
// received the push. reconcile reports pending (exit 3), --apply projects,
// a second pass is a clean no-op, and a remote whose line diverged strands
// the admission without being forced.
func TestForgeReconcileCLI(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "repo")
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"), []byte("#!/bin/sh\ntest -f src/a.txt\n"), 0o755)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	base := gitOut(t, dir, "rev-parse", "HEAD")
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	t.Setenv("JIV_PRINCIPAL", "user:cli@example.com")

	call := func(args ...string) (int, map[string]any) {
		t.Helper()
		var out bytes.Buffer
		code := run(args, strings.NewReader(""), &out, &out)
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%v: non-JSON output (%d): %s", args, code, out.String())
		}
		return code, m
	}
	state := func(m map[string]any) string {
		t.Helper()
		adms, _ := m["admissions"].([]any)
		if len(adms) != 1 {
			t.Fatalf("want one admission, got %v", m)
		}
		return adms[0].(map[string]any)["state"].(string)
	}

	if code, _ := call("init"); code != 0 {
		t.Fatal("init failed")
	}
	_, m := call("intend", "reconcile me", "--footprint", "src/**")
	_, m = call("adopt", "--json", `{"locator":"../wt-rec","intent":"`+m["intent"].(string)+`"}`)
	os.WriteFile(filepath.Join(root, "wt-rec", "src", "a.txt"), []byte("two\n"), 0o644)
	_, m = call("claim", m["attempt"].(string), "--stamp")
	C := m["claim"].(string)
	if code, _ := call("verify", C); code != 0 {
		t.Fatal("verify failed")
	}
	code, m := call("admit", C)
	if code != 0 || m["decision"] != "admit" {
		t.Fatalf("admit: %d %v", code, m)
	}
	admitted := m["produced"].(map[string]any)["commit"].(map[string]any)["value"].(string)

	// Projected by admit: published, clean.
	if code, m := call("forge", "reconcile"); code != 0 || state(m) != "published" {
		t.Fatalf("after admit: %d %v", code, m)
	}

	// Local projection lost: pending until --apply moves it back.
	gitRun(t, dir, "reset", "-q", "--hard", base)
	if code, m := call("forge", "reconcile"); code != 3 || state(m) != "pending" {
		t.Fatalf("rewound: %d %v", code, m)
	}
	if got := gitOut(t, dir, "rev-parse", "main"); got != base {
		t.Fatal("reconcile without --apply moved the ref")
	}
	if code, m := call("forge", "reconcile", "--apply"); code != 0 || state(m) != "published" || m["projected"] != float64(1) {
		t.Fatalf("apply: %d %v", code, m)
	}
	if got := gitOut(t, dir, "rev-parse", "main"); got != admitted {
		t.Fatalf("main at %s, want %s", got, admitted)
	}
	if code, m := call("forge", "reconcile", "--apply"); code != 0 || m["projected"] != float64(0) {
		t.Fatalf("second pass not a no-op: %d %v", code, m)
	}

	// Hosted remote that never received the push.
	remote := filepath.Join(root, "hosted.git")
	gitRun(t, root, "init", "-q", "--bare", remote)
	gitRun(t, dir, "remote", "add", "hosted", remote)
	gitRun(t, dir, "push", "-q", "hosted", base+":refs/heads/main")
	if code, m := call("forge", "reconcile", "--remote", "hosted"); code != 3 || state(m) != "pending" {
		t.Fatalf("remote behind: %d %v", code, m)
	}
	if code, m := call("forge", "reconcile", "--remote", "hosted", "--apply"); code != 0 || state(m) != "published" {
		t.Fatalf("remote apply: %d %v", code, m)
	}
	if got := gitOut(t, remote, "rev-parse", "refs/heads/main"); got != admitted {
		t.Fatalf("remote main at %s, want %s", got, admitted)
	}

	// A remote whose line diverged strands the admission; nothing is forced.
	gitRun(t, dir, "worktree", "add", "-q", "--detach", filepath.Join(root, "diverge"), base)
	os.WriteFile(filepath.Join(root, "diverge", "other.txt"), []byte("x\n"), 0o644)
	gitRun(t, filepath.Join(root, "diverge"), "add", "-A")
	gitRun(t, filepath.Join(root, "diverge"), "commit", "-q", "-m", "someone else's change")
	other := gitOut(t, filepath.Join(root, "diverge"), "rev-parse", "HEAD")
	gitRun(t, dir, "push", "-q", "--force", "hosted", other+":refs/heads/main")
	if code, m := call("forge", "reconcile", "--remote", "hosted", "--apply"); code != 3 || state(m) != "stranded" {
		t.Fatalf("diverged remote: %d %v", code, m)
	}
	if got := gitOut(t, remote, "rev-parse", "refs/heads/main"); got != other {
		t.Fatal("reconcile forced a diverged remote")
	}

	// A URL is refused: credentials never ride in argv.
	if code, m := call("forge", "reconcile", "--remote", "https://example.com/r.git"); code != 1 || m["code"] != "E_SCHEMA" {
		t.Fatalf("url remote: %d %v", code, m)
	}
	// An unconfigured remote name is a named error, not a stranded finding.
	if code, m := call("forge", "reconcile", "--remote", "nowhere"); code != 1 || m["code"] != "E_HOST_UNREACHABLE" {
		t.Fatalf("unknown remote: %d %v", code, m)
	}
}
