// Forge tooling subcommands (WS8.2): the family is to verbs what init and
// admin are — bootstrap/tooling commands, not agent-facing verbs (Article
// X). jiv forge protect converges branch protection onto requiring the jiv
// check run; jiv forge scan classifies the durable line and surfaces merges
// made outside the gate (SC-05). Scan exit codes mirror admit: 3 when the
// line is not clean, so scripts and CI can branch on it.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/forge"
	"jiv.dev/jiv/internal/repo"
)

func runForge(args []string, stdout io.Writer, human bool) int {
	if len(args) == 0 {
		return fail(stdout, human, errs.New("E_SCHEMA", "forge takes a subcommand: protect, scan or reconcile", "",
			"forge automates branch protection, scans the durable line and projects recorded admissions onto it; none of them changes the ledger",
			"jiv forge protect --repo owner/name --branch main  |  jiv forge scan --durable-ref refs/heads/main  |  jiv forge reconcile --apply"))
	}
	switch args[0] {
	case "protect":
		return runForgeProtect(args[1:], stdout, human)
	case "scan":
		return runForgeScan(args[1:], stdout, human)
	case "reconcile":
		return runForgeReconcile(args[1:], stdout, human)
	default:
		return fail(stdout, human, errs.New("E_SCHEMA", "unknown forge subcommand", args[0],
			"forge automates branch protection (protect), scans the durable line (scan) and projects recorded admissions onto it (reconcile)",
			"jiv forge protect --repo owner/name --branch main  |  jiv forge scan --durable-ref refs/heads/main  |  jiv forge reconcile --apply"))
	}
}

// forgeFlags is the parsed flag set shared by the subcommands.
type forgeFlags struct {
	repo, branch, context, forgeURL, tokenEnv, durableRef, since, remote string
	strict, enforceAdmins, apply                                         bool
}

func parseForgeFlags(args []string, f *forgeFlags) error {
	for i := 0; i < len(args); i++ {
		a := args[i]
		key, val, hasVal := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		next := func() (string, bool) {
			if hasVal {
				return val, true
			}
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return "", false
		}
		switch key {
		case "repo":
			f.repo, _ = next()
		case "branch":
			f.branch, _ = next()
		case "context":
			f.context, _ = next()
		case "forge-url":
			f.forgeURL, _ = next()
		case "token-env":
			f.tokenEnv, _ = next()
		case "durable-ref":
			f.durableRef, _ = next()
		case "since":
			f.since, _ = next()
		case "remote":
			f.remote, _ = next()
		case "apply":
			f.apply = !hasVal || val == "true"
		case "strict":
			f.strict = !hasVal || val == "true"
		case "enforce-admins":
			f.enforceAdmins = !hasVal || val == "true"
		default:
			return errs.New("E_SCHEMA", "unknown flag for forge", "--"+key,
				"forge protect: --repo --branch --context --forge-url --token-env --strict --enforce-admins; forge scan: --durable-ref --since; forge reconcile: --apply --remote",
				"jiv forge protect --repo owner/name --branch main")
		}
	}
	return nil
}

func runForgeProtect(args []string, stdout io.Writer, human bool) int {
	f := &forgeFlags{forgeURL: os.Getenv("JIV_FORGE_URL"), tokenEnv: "JIV_FORGE_TOKEN"}
	if err := parseForgeFlags(args, f); err != nil {
		return fail(stdout, human, err)
	}
	token := os.Getenv(f.tokenEnv)
	if token == "" {
		return fail(stdout, human, errs.New("E_SCHEMA", "the forge token environment variable is not set", f.tokenEnv,
			"branch protection needs a token with repo administration rights; pass the variable's name, never the token itself",
			"JIV_FORGE_TOKEN=ghp_... jiv forge protect --repo owner/name --branch main"))
	}
	if f.forgeURL == "" {
		f.forgeURL = "https://api.github.com"
	}
	spec := forge.ProtectionSpec{
		Repo:          f.repo,
		Branch:        f.branch,
		CheckContext:  f.context,
		Strict:        f.strict,
		EnforceAdmins: f.enforceAdmins,
	}
	changed, err := forge.EnsureProtection(context.Background(), &forge.LiveProtectionClient{BaseURL: f.forgeURL, Token: token}, spec)
	if err != nil {
		return fail(stdout, human, err)
	}
	out, _ := json.Marshal(map[string]any{
		"repo":           spec.Repo,
		"branch":         spec.Branch,
		"required_check": spec.Context(),
		"strict":         spec.Strict,
		"enforce_admins": spec.EnforceAdmins,
		"updated":        changed,
	})
	emit(stdout, human, out)
	return 0
}

func runForgeScan(args []string, stdout io.Writer, human bool) int {
	f := &forgeFlags{durableRef: "refs/heads/main"}
	if err := parseForgeFlags(args, f); err != nil {
		return fail(stdout, human, err)
	}
	r, err := repo.Open(".")
	if err != nil {
		return fail(stdout, human, err)
	}
	defer r.Close()
	res, err := forge.ScanDurableLine(context.Background(),
		forge.GitDurable{Repo: r.Git}, forge.GraphLedger{G: r.Graph}, f.durableRef, f.since)
	if err != nil {
		return fail(stdout, human, err)
	}
	out, _ := json.Marshal(res)
	emit(stdout, human, out)
	if !res.Clean() {
		// Deny-shaped exit so CI and scripts can branch on a bypass (SC-05).
		fmt.Fprintln(os.Stderr, res.Summary())
		return 3
	}
	return 0
}

// runForgeReconcile projects recorded admissions onto the durable line
// (Article I). admit records before it moves the ref; a move that failed —
// locally, or on a hosted remote such as an Artifacts repository — leaves
// the admission pending until a pass with --apply fast-forwards it. The
// ledger is only read: publication is derived from git, never recorded.
// Exits 3 while any admission is pending or stranded.
func runForgeReconcile(args []string, stdout io.Writer, human bool) int {
	f := &forgeFlags{}
	if err := parseForgeFlags(args, f); err != nil {
		return fail(stdout, human, err)
	}
	if strings.Contains(f.remote, ":") || strings.Contains(f.remote, "/") {
		// A URL would put credentials in argv and in every error printed.
		return fail(stdout, human, errs.New("E_SCHEMA", "--remote takes a configured remote name, not a URL", f.remote,
			"credentials stay in git's remote configuration and credential helpers, never in jiv's argv or output",
			"git remote add artifacts <url>  &&  jiv forge reconcile --remote artifacts --apply"))
	}
	r, err := repo.Open(".")
	if err != nil {
		return fail(stdout, human, err)
	}
	defer r.Close()
	var p forge.Projection = forge.LocalProjection{Repo: r.Git}
	if f.remote != "" {
		p = forge.RemoteProjection{Repo: r.Git, Remote: f.remote}
	}
	res, err := forge.Reconcile(context.Background(), p, forge.GraphAdmissions{G: r.Graph}, f.apply)
	if err != nil {
		return fail(stdout, human, err)
	}
	out, _ := json.Marshal(res)
	emit(stdout, human, out)
	if !res.Clean() {
		fmt.Fprintln(os.Stderr, res.Summary())
		return 3
	}
	return 0
}
