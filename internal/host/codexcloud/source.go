// The TaskSource boundary: the only place that knows a vendor surface
// exists. Three surfaces behind one interface, keyed by locator scheme —
// hosted Agents API sessions, self-hosted SDK runs, and the GitHub PR
// projection for product tasks (spec: "Shape: internal/host/codexcloud").
package codexcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/host"
)

// Locator grammar: codex://<surface>/<owner>/<name>/<task>. The uniform
// four-segment shape keeps locators parseable without per-surface
// knowledge and matches the recorded fixture corpus. surface is
// "agents-api" | "sdk" | "github"; task is a session id, run id, or PR
// number respectively.
type TaskRef struct {
	Source string
	Repo   string
	Task   string
}

// TaskInfo is what a surface reports about its task. Base and Candidate
// are the tree digests the vendor claims — words, until the adapter has
// fetched the objects and re-hashed them (E_TREE_MISMATCH otherwise).
type TaskInfo struct {
	Base      digest.Digest
	Candidate digest.Digest
	// FinalMessage is the task's final assistant message, when the surface
	// supplies one. Empty means unavailable — the claim falls back to
	// producer-supplied rationale; never composed text.
	FinalMessage string
}

// TaskSource is the only thing that knows a vendor surface exists. Events
// returns the allowlisted action-evidence stream; empty-and-nil with no
// error means the surface has none, which degrades coverage to tree-only
// (FR-204) — never a failure.
type TaskSource interface {
	Task(ctx context.Context, ref TaskRef) (TaskInfo, error)
	Events(ctx context.Context, ref TaskRef) ([]host.Event, error)
}

// endpointEnv is the base URL of the Codex vendor surface the adapter talks
// to. Unset or empty is E_HOST_UNREACHABLE with the remediation named — an
// adapter with no vendor is unreachable, not empty-handed.
const endpointEnv = "JIV_CODEX_ENDPOINT"

// parseLocator decodes codex://<surface>/<owner>/<name>/<task>. Any other
// scheme or shape — including the codex://sdk/<thread-id> shorthand — is
// E_HOST_UNREACHABLE: fail closed, never best-effort (Article VII).
func parseLocator(locator string) (TaskRef, error) {
	u, err := url.Parse(locator)
	if err != nil || u.Scheme != "codex" {
		return TaskRef{}, errs.New("E_HOST_UNREACHABLE", "locator is not a codex task locator", locator,
			"expected codex://<surface>/<owner>/<name>/<task>", "")
	}
	surface := u.Host
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	if surface == "" || len(segs) != 3 {
		return TaskRef{}, errs.New("E_HOST_UNREACHABLE", "locator does not have the codex://<surface>/<owner>/<name>/<task> shape", locator,
			"", "")
	}
	for _, s := range append(segs, surface) {
		if s == "" {
			return TaskRef{}, errs.New("E_HOST_UNREACHABLE", "locator has an empty segment", locator, "", "")
		}
	}
	switch surface {
	case "agents-api", "sdk", "github":
	default:
		return TaskRef{}, errs.New("E_HOST_UNREACHABLE", "unknown codex vendor surface", surface,
			"this adapter speaks agents-api, sdk, and github", "")
	}
	return TaskRef{Source: surface, Repo: segs[0] + "/" + segs[1], Task: segs[2]}, nil
}

// sourceFor picks the TaskSource for a parsed locator. The vendor client
// is built here so endpoint misconfiguration surfaces as E_HOST_UNREACHABLE
// at the same boundary as every other vendor failure.
func sourceFor(ref TaskRef) (TaskSource, error) {
	client, err := newVendorClient()
	if err != nil {
		return nil, err
	}
	switch ref.Source {
	case "agents-api":
		return agentsAPISource{client}, nil
	case "sdk":
		return sdkSource{client}, nil
	case "github":
		return githubSource{client}, nil
	}
	return nil, errs.New("E_HOST_UNREACHABLE", "unknown codex vendor surface", ref.Source, "", "")
}

// vendorClient is the adapter's one piece of network code — the repo's
// first (DECISIONS.md). stdlib net/http only; D-21's discipline holds: git
// still shells out, the HTTP client is adapter-local.
type vendorClient struct {
	base *url.URL
	http *http.Client
}

// maxVendorResponse caps a single vendor response at 32 MiB — tree objects
// and event streams, not arbitrary payloads.
const maxVendorResponse = 32 << 20

var errVendor404 = errors.New("vendor returned 404")

func newVendorClient() (*vendorClient, error) {
	raw := strings.TrimSpace(os.Getenv(endpointEnv))
	if raw == "" {
		return nil, errs.New("E_HOST_UNREACHABLE", "no Codex vendor endpoint configured", endpointEnv+" is unset",
			"the codex-cloud adapter needs the vendor base URL to resolve cloud tasks", "export "+endpointEnv+"=<base-url>")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errs.New("E_HOST_UNREACHABLE", "Codex vendor endpoint is not an http(s) URL", raw,
			"", "export "+endpointEnv+"=<base-url>")
	}
	return &vendorClient{base: u, http: &http.Client{Timeout: 30 * time.Second}}, nil
}

// fetch GETs a vendor path. 404 maps to the errVendor404 sentinel so each
// caller decides what absence means: a missing task is unreachable, a
// missing event stream is honest degradation (FR-204), a missing object is
// an expired tree.
func (c *vendorClient) fetch(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base.JoinPath(path).String(), nil)
	if err != nil {
		return nil, errs.Internal(err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "vendor request failed", c.base.Host+path, err.Error(), "")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errVendor404
	case resp.StatusCode != http.StatusOK:
		return nil, errs.New("E_HOST_UNREACHABLE", "vendor returned an unexpected status", fmt.Sprintf("%d %s", resp.StatusCode, path),
			"", "")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxVendorResponse))
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "reading the vendor response failed", path, err.Error(), "")
	}
	return b, nil
}

// getObject fetches one git object by oid and verifies it: the bytes must
// hash back to the oid they were fetched under. A 404 is E_TREE_EXPIRED
// (the source has expired the tree); a hash mismatch is E_TREE_MISMATCH —
// what a compromised or buggy vendor looks like.
func (c *vendorClient) getObject(ctx context.Context, oid string) ([]byte, error) {
	b, err := c.fetch(ctx, "/objects/"+oid)
	if err != nil {
		if errors.Is(err, errVendor404) {
			return nil, errs.New("E_TREE_EXPIRED", "vendor no longer serves a tree object", oid,
				"the TaskSource reported this digest but its object store has expired it", "")
		}
		return nil, err
	}
	if err := hashBack(oid, b); err != nil {
		return nil, err
	}
	return b, nil
}

// parseTreeDigest parses a vendor-reported "git-tree-sha1:<40 hex>" word.
// The recorded surfaces are sha1; anything else is unreachable — the
// adapter never mixes object formats (D-20).
func parseTreeDigest(s string) (digest.Digest, error) {
	kind, value, ok := strings.Cut(s, ":")
	if !ok {
		return digest.Digest{}, errs.New("E_HOST_UNREACHABLE", "vendor reported a digest without a kind", s, "", "")
	}
	d := digest.Digest{Kind: kind, Value: strings.ToLower(value)}
	if d.Kind != digest.KindGitTreeSHA1 {
		return digest.Digest{}, errs.New("E_HOST_UNREACHABLE", "vendor reported tree digest kind "+d.Kind+"; the recorded surfaces are sha1", s, "", "")
	}
	if err := d.Validate(); err != nil {
		return digest.Digest{}, errs.New("E_HOST_UNREACHABLE", "vendor reported a malformed tree digest", s, err.Error(), "")
	}
	return d, nil
}

// agentsAPISource is the hosted Agents API (public beta, Sep 2026): session
// metadata carries the output tree and final message; per-session event
// streams are not yet established in primary docs (spec O2) — an absent
// stream degrades coverage to tree-only, never an error.
type agentsAPISource struct{ c *vendorClient }

func (s agentsAPISource) Task(ctx context.Context, ref TaskRef) (TaskInfo, error) {
	b, err := s.c.fetch(ctx, "/agents-api/v1/sessions/"+ref.Task)
	if err != nil {
		if errors.Is(err, errVendor404) {
			return TaskInfo{}, unreachableTask(ref)
		}
		return TaskInfo{}, err
	}
	var m struct {
		Output struct {
			FinalMessage string `json:"final_message"`
			Tree         struct {
				Base      string `json:"base"`
				Candidate string `json:"candidate"`
			} `json:"tree"`
		} `json:"output"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return TaskInfo{}, errs.New("E_HOST_UNREACHABLE", "session metadata is not the recorded shape", ref.Task, err.Error(), "")
	}
	base, err := parseTreeDigest(m.Output.Tree.Base)
	if err != nil {
		return TaskInfo{}, err
	}
	cand, err := parseTreeDigest(m.Output.Tree.Candidate)
	if err != nil {
		return TaskInfo{}, err
	}
	return TaskInfo{Base: base, Candidate: cand, FinalMessage: m.Output.FinalMessage}, nil
}

func (s agentsAPISource) Events(ctx context.Context, ref TaskRef) ([]host.Event, error) {
	return streamEvents(ctx, s.c, "/agents-api/v1/sessions/"+ref.Task+"/events", ref)
}

// sdkSource is the self-hosted surface (SDK / app-server / codex exec): the
// one place with structured output and a full streamed event run.
type sdkSource struct{ c *vendorClient }

func (s sdkSource) Task(ctx context.Context, ref TaskRef) (TaskInfo, error) {
	b, err := s.c.fetch(ctx, "/sdk/v1/runs/"+ref.Task)
	if err != nil {
		if errors.Is(err, errVendor404) {
			return TaskInfo{}, unreachableTask(ref)
		}
		return TaskInfo{}, err
	}
	var m struct {
		FinalMessage  string `json:"final_message"`
		BaseTree      string `json:"base_tree"`
		CandidateTree string `json:"candidate_tree"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return TaskInfo{}, errs.New("E_HOST_UNREACHABLE", "run metadata is not the recorded shape", ref.Task, err.Error(), "")
	}
	base, err := parseTreeDigest(m.BaseTree)
	if err != nil {
		return TaskInfo{}, err
	}
	cand, err := parseTreeDigest(m.CandidateTree)
	if err != nil {
		return TaskInfo{}, err
	}
	return TaskInfo{Base: base, Candidate: cand, FinalMessage: m.FinalMessage}, nil
}

func (s sdkSource) Events(ctx context.Context, ref TaskRef) ([]host.Event, error) {
	return streamEvents(ctx, s.c, "/sdk/v1/runs/"+ref.Task+"/events", ref)
}

// githubSource is the product path: ChatGPT-product cloud tasks expose no
// public task API, so the surface is the PR projection. Tree digests come
// from the recorded tree projection view of the PR; no events and no final
// message exist (GAPS.md) — coverage degrades to tree-only (FR-204).
type githubSource struct{ c *vendorClient }

func (s githubSource) Task(ctx context.Context, ref TaskRef) (TaskInfo, error) {
	base := "/github/repos/" + ref.Repo + "/pulls/" + ref.Task
	if _, err := s.c.fetch(ctx, base); err != nil {
		if errors.Is(err, errVendor404) {
			return TaskInfo{}, unreachableTask(ref)
		}
		return TaskInfo{}, err
	}
	b, err := s.c.fetch(ctx, base+"/trees")
	if err != nil {
		if errors.Is(err, errVendor404) {
			return TaskInfo{}, errs.New("E_HOST_UNREACHABLE", "PR tree projection is unavailable", ref.Task, "", "")
		}
		return TaskInfo{}, err
	}
	var view struct {
		Base      string `json:"base"`
		Candidate string `json:"candidate"`
	}
	if err := json.Unmarshal(b, &view); err != nil {
		return TaskInfo{}, errs.New("E_HOST_UNREACHABLE", "PR tree projection is not the recorded shape", ref.Task, err.Error(), "")
	}
	tb, err := parseTreeDigest(view.Base)
	if err != nil {
		return TaskInfo{}, err
	}
	tc, err := parseTreeDigest(view.Candidate)
	if err != nil {
		return TaskInfo{}, err
	}
	return TaskInfo{Base: tb, Candidate: tc}, nil
}

// Events on the product path: the PR projection supplies no stream. nil,
// nil — degradation, not error (FR-204).
func (s githubSource) Events(context.Context, TaskRef) ([]host.Event, error) { return nil, nil }

// streamEvents fetches an NDJSON event stream and projects it onto the
// allowlist. A 404 is an absent stream: nil, nil (FR-204) — never an error.
func streamEvents(ctx context.Context, c *vendorClient, path string, ref TaskRef) ([]host.Event, error) {
	b, err := c.fetch(ctx, path)
	if err != nil {
		if errors.Is(err, errVendor404) {
			return nil, nil
		}
		return nil, err
	}
	events, err := projectEvents(b)
	if err != nil {
		return nil, errs.New("E_HOST_UNREACHABLE", "vendor event stream violates the recorded shape", ref.Task, err.Error(), "")
	}
	return events, nil
}

func unreachableTask(ref TaskRef) error {
	return errs.New("E_HOST_UNREACHABLE", "task not found on the "+ref.Source+" surface", ref.Task,
		ref.Repo, "check the locator: codex://"+ref.Source+"/"+ref.Repo+"/<task>")
}
