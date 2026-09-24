// Branch-protection endpoints for the githubfake double. GitHub's wire:
// GET  returns the protection or 404; PUT validates strictly (unknown
// fields, missing required_status_checks, empty checks, missing
// enforce_admins are 4xx) and stores the settings. The fake records every
// attempt — even failures — so tests can assert on the wire behavior.
package githubfake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// StatusCheck is one entry of required_status_checks.checks. AppID is the
// GitHub App id for checks created by an App (optional).
type StatusCheck struct {
	Context string `json:"context"`
	AppID   *int64 `json:"app_id,omitempty"`
}

// RequiredStatusChecks mirrors GitHub's required_status_checks object.
type RequiredStatusChecks struct {
	Strict bool          `json:"strict"`
	Checks []StatusCheck `json:"checks"`
}

// Enabled is GitHub's boolean-as-object shape for enforce_admins,
// allow_force_pushes, and allow_deletions.
type Enabled struct {
	Enabled bool `json:"enabled"`
}

// Protection is the stored protection shape. required_pull_request_reviews
// and restrictions are round-tripped verbatim: this fake stores raw JSON so
// consumers that overwrite protection cannot silently clobber settings they
// do not model.
type Protection struct {
	RequiredStatusChecks       *RequiredStatusChecks `json:"required_status_checks"`
	EnforceAdmins              Enabled               `json:"enforce_admins"`
	RequiredPullRequestReviews *json.RawMessage      `json:"required_pull_request_reviews"`
	Restrictions               *json.RawMessage      `json:"restrictions"`
	AllowForcePushes           *Enabled              `json:"allow_force_pushes,omitempty"`
	AllowDeletions             *Enabled              `json:"allow_deletions,omitempty"`
}

// ProtectionCall records one protection API attempt.
type ProtectionCall struct {
	Method string
	Repo   string
	Branch string
}

type protectionKey struct{ repo, branch string }

func protectionKeyFromPath(path string) (protectionKey, error) {
	rest, ok := strings.CutPrefix(path, "/repos/")
	if !ok {
		return protectionKey{}, fmt.Errorf("not a repo path")
	}
	suffix := "/protection"
	rest, ok = strings.CutSuffix(rest, suffix)
	if !ok {
		return protectionKey{}, fmt.Errorf("not a protection path")
	}
	repo, branch, ok := strings.Cut(rest, "/branches/")
	if !ok || repo == "" || branch == "" {
		return protectionKey{}, fmt.Errorf("no branch segment")
	}
	return protectionKey{repo: repo, branch: branch}, nil
}

// protectionStore is the fake's branch-protection state.
type protectionStore struct {
	mu    sync.Mutex
	m     map[protectionKey]Protection
	calls []ProtectionCall
}

func newProtectionStore() *protectionStore {
	return &protectionStore{m: map[protectionKey]Protection{}}
}

func (p *protectionStore) record(repo, branch, method string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, ProtectionCall{Method: method, Repo: repo, Branch: branch})
}

// ProtectionUpdate is the PUT wire shape: GitHub takes bare booleans for
// enforce_admins/allow_* on PUT, while GET returns the object form.
type ProtectionUpdate struct {
	RequiredStatusChecks       *RequiredStatusChecks `json:"required_status_checks"`
	EnforceAdmins              bool                  `json:"enforce_admins"`
	RequiredPullRequestReviews *json.RawMessage      `json:"required_pull_request_reviews"`
	Restrictions               *json.RawMessage      `json:"restrictions"`
	AllowForcePushes           *bool                 `json:"allow_force_pushes"`
	AllowDeletions             *bool                 `json:"allow_deletions"`
}

func (u ProtectionUpdate) render() Protection {
	p := Protection{
		RequiredStatusChecks:       u.RequiredStatusChecks,
		EnforceAdmins:              Enabled{Enabled: u.EnforceAdmins},
		RequiredPullRequestReviews: u.RequiredPullRequestReviews,
		Restrictions:               u.Restrictions,
	}
	if u.AllowForcePushes != nil {
		e := Enabled{Enabled: *u.AllowForcePushes}
		p.AllowForcePushes = &e
	}
	if u.AllowDeletions != nil {
		e := Enabled{Enabled: *u.AllowDeletions}
		p.AllowDeletions = &e
	}
	return p
}

// decodeEnabled accepts either a bare boolean or the {"enabled":...} object.
func decodeEnabled(raw json.RawMessage) error {
	s := strings.TrimSpace(string(raw))
	if s == "true" || s == "false" {
		return nil
	}
	var e Enabled
	return json.Unmarshal(raw, &e)
}

// ValidateProtection checks the PUT body the way GitHub does. Exported so
// tests can reuse the validation rules.
func ValidateProtection(body []byte) error {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(body, &probe); err != nil {
		return fmt.Errorf("malformed JSON: %w", err)
	}
	allowed := map[string]bool{
		"required_status_checks": true, "enforce_admins": true,
		"required_pull_request_reviews": true, "restrictions": true,
		"required_conversation_resolution": true, "lock_branch": true,
		"allow_forks_syncing": true, "block_creations": true,
		"allow_force_pushes": true, "allow_deletions": true,
	}
	for k := range probe {
		if !allowed[k] {
			return fmt.Errorf("unknown field %q", k)
		}
	}
	raw, ok := probe["required_status_checks"]
	if !ok || string(raw) == "null" {
		return fmt.Errorf("required_status_checks is required")
	}
	var rsc RequiredStatusChecks
	if err := json.Unmarshal(raw, &rsc); err != nil {
		return fmt.Errorf("required_status_checks: %w", err)
	}
	if len(rsc.Checks) == 0 {
		return fmt.Errorf("required_status_checks.checks must not be empty")
	}
	raw, ok = probe["enforce_admins"]
	if !ok || string(raw) == "null" {
		return fmt.Errorf("enforce_admins is required")
	}
	if err := decodeEnabled(raw); err != nil {
		return fmt.Errorf("enforce_admins: %w", err)
	}
	for _, k := range []string{"allow_force_pushes", "allow_deletions"} {
		if raw, ok := probe[k]; ok && string(raw) != "null" {
			if err := decodeEnabled(raw); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
	}
	return nil
}

// handleProtection serves GET/PUT on
// /repos/{repo}/branches/{branch}/protection. The whole path after
// /branches/ is the branch name, so slashed branches resolve correctly.
func (f *Fake) handleProtection(w http.ResponseWriter, r *http.Request) {
	key, err := protectionKeyFromPath(r.URL.Path)
	if err != nil {
		http.Error(w, `{"message":"not a protection path"}`, http.StatusNotFound)
		return
	}
	f.mu.Lock()
	failStatus := f.failStatus
	f.mu.Unlock()
	if failStatus != 0 {
		http.Error(w, `{"message":"injected failure"}`, failStatus)
		return
	}

	switch r.Method {
	case http.MethodGet:
		// A 404 is a successful query (the branch is simply unprotected);
		// only validation failures stay unrecorded, like check runs.
		f.protect.record(key.repo, key.branch, r.Method)
		f.protect.mu.Lock()
		prot, ok := f.protect.m[key]
		f.protect.mu.Unlock()
		if !ok {
			http.Error(w, `{"message":"Branch not protected"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(prot)
	case http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"message":"cannot read body"}`, http.StatusBadRequest)
			return
		}
		if verr := ValidateProtection(body); verr != nil {
			code := http.StatusUnprocessableEntity
			if strings.Contains(verr.Error(), "unknown field") || strings.Contains(verr.Error(), "malformed") {
				code = http.StatusBadRequest
			}
			http.Error(w, fmt.Sprintf(`{"message":%q}`, verr.Error()), code)
			return
		}
		var up ProtectionUpdate
		if err := json.Unmarshal(body, &up); err != nil {
			http.Error(w, `{"message":"invalid payload"}`, http.StatusBadRequest)
			return
		}
		prot := up.render()
		f.protect.mu.Lock()
		f.protect.m[key] = prot
		f.protect.mu.Unlock()
		f.protect.record(key.repo, key.branch, r.Method)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(prot)
	default:
		http.Error(w, `{"message":"unsupported method"}`, http.StatusMethodNotAllowed)
	}
}

// Protection returns the stored protection for a branch (test accessor).
func (f *Fake) Protection(repo, branch string) (Protection, bool) {
	f.protect.mu.Lock()
	defer f.protect.mu.Unlock()
	p, ok := f.protect.m[protectionKey{repo: repo, branch: branch}]
	return p, ok
}

// ProtectionCalls returns every protection API attempt, including rejected
// ones.
func (f *Fake) ProtectionCalls() []ProtectionCall {
	f.protect.mu.Lock()
	defer f.protect.mu.Unlock()
	out := make([]ProtectionCall, len(f.protect.calls))
	copy(out, f.protect.calls)
	return out
}

// SeedProtection stages pre-existing protection so tests can exercise
// repositories that already require other checks.
func (f *Fake) SeedProtection(repo, branch string, p Protection) {
	f.protect.mu.Lock()
	defer f.protect.mu.Unlock()
	f.protect.m[protectionKey{repo: repo, branch: branch}] = p
}
