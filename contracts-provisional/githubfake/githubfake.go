// Package githubfake is the GitHub Checks API double for forge tests
// (T-41; the codexfake precedent). It serves the create-check-run endpoint
// over httptest, validates the payload the way GitHub does, records every
// call, and can inject API failures — so delivery code is exercised against
// the real HTTP shape without ever touching live GitHub.
package githubfake

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

// Output is the check-run output object (the GitHub wire shape).
type Output struct {
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// CheckRunInput is the create-check-run payload (the subset the forge uses).
type CheckRunInput struct {
	Name       string `json:"name"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	Output     Output `json:"output"`
}

// Call is one recorded create-check-run request.
type Call struct {
	Repo   string // "owner/repo"
	Token  string // bearer credential as sent
	Input  CheckRunInput
	Status int // HTTP status the fake answered with
}

// Fake is the double. New starts its server; Close stops it.
type Fake struct {
	URL string

	srv *httptest.Server

	mu         sync.Mutex
	calls      []Call
	failStatus int // 0 = healthy; otherwise every request fails with this status

	protect *protectionStore
}

// New starts the fake Checks API server.
func New() *Fake {
	f := &Fake{protect: newProtectionStore()}
	mux := http.NewServeMux()
	// One dispatcher for /repos/...: ServeMux wildcards conflict with the
	// literal segments of the protection path, so routing is by hand.
	mux.HandleFunc("/repos/", f.routeRepo)
	f.srv = httptest.NewServer(mux)
	f.URL = f.srv.URL
	return f
}

// Close stops the server.
func (f *Fake) Close() { f.srv.Close() }

// SetError makes every subsequent request fail with the given HTTP status
// (0 restores health).
func (f *Fake) SetError(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failStatus = status
}

// Calls returns a copy of the recorded calls.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Call, len(f.calls))
	copy(out, f.calls)
	return out
}

// routeRepo dispatches /repos/... by path: POST .../check-runs creates
// check runs; GET/PUT .../branches/{branch}/protection reads and writes
// branch protection (the whole tail after /branches/ is the branch name, so
// slashed branches resolve correctly).
func (f *Fake) routeRepo(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/repos/")
	if !ok || rest == "" {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	if r.Method == http.MethodPost {
		if repo, ok := strings.CutSuffix(rest, "/check-runs"); ok && repo != "" {
			f.createCheckRun(w, r, repo)
			return
		}
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodPut) && strings.HasSuffix(rest, "/protection") {
		f.handleProtection(w, r)
		return
	}
	http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
}

func (f *Fake) createCheckRun(w http.ResponseWriter, r *http.Request, repo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failStatus != 0 {
		http.Error(w, `{"message":"injected failure"}`, f.failStatus)
		return
	}
	var in CheckRunInput
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		http.Error(w, `{"message":"invalid payload"}`, http.StatusBadRequest)
		return
	}
	if in.Name == "" || in.HeadSHA == "" {
		http.Error(w, `{"message":"name and head_sha are required"}`, http.StatusUnprocessableEntity)
		return
	}
	switch in.Status {
	case "completed", "in_progress", "queued":
	default:
		http.Error(w, `{"message":"invalid status"}`, http.StatusUnprocessableEntity)
		return
	}
	if in.Status == "completed" {
		switch in.Conclusion {
		case "success", "failure", "neutral", "skipped", "timed_out", "cancelled", "action_required":
		default:
			http.Error(w, `{"message":"conclusion is required when status is completed"}`, http.StatusUnprocessableEntity)
			return
		}
	}
	call := Call{
		Repo:   repo,
		Token:  strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "),
		Input:  in,
		Status: http.StatusCreated,
	}
	f.calls = append(f.calls, call)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":         1,
		"name":       in.Name,
		"head_sha":   in.HeadSHA,
		"status":     in.Status,
		"conclusion": in.Conclusion,
		"html_url":   "https://github.invalid/owner/repo/runs/1",
	})
}
