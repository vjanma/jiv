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

func TestParseFlags(t *testing.T) {
	in := map[string]any{}
	if err := parseFlags("intend", []string{"make it stream", "--footprint", "src/**", "--footprint=docs/**", "--parent", "sha256:abc"}, in); err != nil {
		t.Fatal(err)
	}
	if in["goal"] != "make it stream" || len(in["footprint"].([]any)) != 2 || in["parent"] != "sha256:abc" {
		t.Fatalf("%v", in)
	}
	in = map[string]any{}
	if err := parseFlags("verify", []string{"c1", "c2", "--wait"}, in); err != nil {
		t.Fatal(err)
	}
	if len(in["claims"].([]any)) != 2 || in["wait"] != true {
		t.Fatalf("%v", in)
	}
	in = map[string]any{}
	if err := parseFlags("claim", []string{"--attempt", "a1", "--stamp", "--fulfills=false"}, in); err != nil {
		t.Fatal(err)
	}
	if in["attempt"] != "a1" || in["stamp"] != true || in["fulfills"] != false {
		t.Fatalf("%v", in)
	}
	if err := parseFlags("why", []string{"--bogus", "x"}, map[string]any{}); err == nil {
		t.Fatal("unknown flag accepted")
	}
	if err := parseFlags("why", []string{"a", "b"}, map[string]any{}); err == nil {
		t.Fatal("extra positional accepted")
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// TestCLIRoundTrip drives the CLI entry point in-process on a sample repository.
func TestCLIRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".jiv/checks"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/a.txt"), []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".jiv/checks/ci.sh"), []byte("#!/bin/sh\ntest -f src/a.txt\n"), 0o755)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	t.Setenv("JIV_PRINCIPAL", "user:cli@example.com")

	call := func(args ...string) (int, map[string]any) {
		var out bytes.Buffer
		code := run(args, strings.NewReader(""), &out, &out)
		var m map[string]any
		if err := json.Unmarshal(out.Bytes(), &m); err != nil {
			t.Fatalf("%v: non-JSON output (%d): %s", args, code, out.String())
		}
		return code, m
	}
	// Verbs before init fail closed with a teaching error.
	if code, m := call("intend", "x", "--footprint", "src/**"); code != 1 || m["code"] != "E_NOT_INITIALIZED" || m["example"] != "jiv init" {
		t.Fatalf("%d %v", code, m)
	}
	if code, m := call("init"); code != 0 || m["principal"] != "user:cli@example.com" {
		t.Fatalf("%d %v", code, m)
	}
	code, m := call("intend", "stream it", "--footprint", "src/**")
	if code != 0 || m["intent"] == nil {
		t.Fatalf("%d %v", code, m)
	}
	I := m["intent"].(string)
	// JSON input path.
	code, m = call("adopt", "--json", `{"locator":"../wt-cli","intent":"`+I+`"}`)
	if code != 0 {
		t.Fatalf("%d %v", code, m)
	}
	A := m["attempt"].(string)
	os.WriteFile(filepath.Join(dir, "..", "wt-cli", "src", "a.txt"), []byte("two\n"), 0o644)
	code, m = call("claim", A, "--stamp")
	if code != 0 {
		t.Fatalf("%d %v", code, m)
	}
	C := m["claim"].(string)
	if code, _ := call("verify", C); code != 0 {
		t.Fatal("verify failed")
	}
	code, m = call("admit", C)
	if code != 0 || m["decision"] != "admit" {
		t.Fatalf("%d %v", code, m)
	}
	// Unknown verb and unknown flag are named errors with examples.
	if code, m := call("sync"); code != 1 || m["code"] != "E_UNKNOWN_VERB" {
		t.Fatalf("%d %v", code, m)
	}
	if code, m := call("why", "--nope"); code != 1 || m["code"] != "E_SCHEMA" {
		t.Fatalf("%d %v", code, m)
	}
	// --human renders text, not JSON.
	var out bytes.Buffer
	if code := run([]string{"why", "src/a.txt:1", "--human"}, strings.NewReader(""), &out, &out); code != 0 || !strings.Contains(out.String(), "record: chain") {
		t.Fatalf("%d %s", code, out.String())
	}
	// --budget truncates with steering.
	if code, m := call("why", "src/a.txt:1", "--budget", "80"); code != 0 || m["_steering"] == nil {
		t.Fatalf("%d %v", code, m)
	}
}
