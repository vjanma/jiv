// Tests for the githubfake double itself: it must validate payloads the way
// GitHub does, record calls faithfully, and inject failures on demand.
package githubfake

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func post(fake *Fake, repo, body, token string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, fake.URL+"/repos/"+repo+"/check-runs", bytes.NewReader([]byte(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return http.DefaultClient.Do(req)
}

func TestRecordsValidCreate(t *testing.T) {
	fake := New()
	defer fake.Close()

	body := `{"name":"jiv","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"completed","conclusion":"success",
		"output":{"title":"admitted under policy default@1","summary":"admitted under policy default@1"}}`
	resp, err := post(fake, "owner/repo", body, "tok-1")
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	calls := fake.Calls()
	if len(calls) != 1 {
		t.Fatalf("recorded %d calls, want 1", len(calls))
	}
	c := calls[0]
	if c.Repo != "owner/repo" || c.Token != "tok-1" {
		t.Fatalf("call repo/token = %q/%q, want owner/repo/tok-1", c.Repo, c.Token)
	}
	if c.Input.Name != "jiv" || c.Input.HeadSHA == "" || c.Input.Conclusion != "success" {
		t.Fatalf("recorded input = %+v", c.Input)
	}
	if c.Input.Output.Title != "admitted under policy default@1" {
		t.Fatalf("recorded output.title = %q", c.Input.Output.Title)
	}
}

func TestRejectsInvalidPayloads(t *testing.T) {
	fake := New()
	defer fake.Close()

	cases := map[string]struct {
		body   string
		status int
	}{
		"missing name": {
			body:   `{"head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"in_progress"}`,
			status: http.StatusUnprocessableEntity,
		},
		"missing head_sha": {
			body:   `{"name":"jiv","status":"in_progress"}`,
			status: http.StatusUnprocessableEntity,
		},
		"completed without conclusion": {
			body:   `{"name":"jiv","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"completed"}`,
			status: http.StatusUnprocessableEntity,
		},
		"unknown status": {
			body:   `{"name":"jiv","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"bogus"}`,
			status: http.StatusUnprocessableEntity,
		},
		"unknown field": {
			body:   `{"name":"jiv","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"in_progress","bogus":1}`,
			status: http.StatusBadRequest,
		},
	}
	for name, c := range cases {
		resp, err := post(fake, "owner/repo", c.body, "tok")
		if err != nil {
			t.Fatalf("%s: post: %v", name, err)
		}
		if resp.StatusCode != c.status {
			t.Errorf("%s: status = %d, want %d", name, resp.StatusCode, c.status)
		}
		resp.Body.Close()
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("invalid payloads recorded %d calls, want 0", len(calls))
	}
}

func TestInjectedError(t *testing.T) {
	fake := New()
	defer fake.Close()
	fake.SetError(http.StatusForbidden)

	resp, err := post(fake, "owner/repo", `{"name":"jiv","head_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","status":"in_progress"}`, "tok")
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("failed requests recorded %d calls, want 0", len(calls))
	}
}

func TestJSONShapeStable(t *testing.T) {
	// The fake's wire type is the GitHub shape the delivery client marshals
	// against; pin the field names.
	b, err := json.Marshal(CheckRunInput{Name: "jiv", HeadSHA: "h", Status: "in_progress", Output: Output{Title: "t", Summary: "s"}})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	want := `{"name":"jiv","head_sha":"h","status":"in_progress","output":{"title":"t","summary":"s"}}`
	if string(b) != want {
		t.Fatalf("wire = %s, want %s", b, want)
	}
}

func getProtection(fake *Fake, repo, branch string) (*http.Response, error) {
	return http.Get(fake.URL + "/repos/" + repo + "/branches/" + branch + "/protection")
}

func putProtection(fake *Fake, repo, branch, body string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPut, fake.URL+"/repos/"+repo+"/branches/"+branch+"/protection", strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(req)
}

func TestProtectionRoundTrip(t *testing.T) {
	fake := New()
	defer fake.Close()

	resp, err := getProtection(fake, "owner/repo", "main")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unprotected branch: status = %d, want 404", resp.StatusCode)
	}

	body := `{"required_status_checks":{"strict":true,"checks":[{"context":"jiv/claim"}]},` +
		`"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,` +
		`"allow_force_pushes":false,"allow_deletions":false}`
	resp, err = putProtection(fake, "owner/repo", "main", body)
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("put: status = %d", resp.StatusCode)
	}

	resp, err = getProtection(fake, "owner/repo", "main")
	if err != nil {
		t.Fatalf("get after put: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get after put: status = %d", resp.StatusCode)
	}
	var stored Protection
	if err := json.NewDecoder(resp.Body).Decode(&stored); err != nil {
		t.Fatalf("decode stored: %v", err)
	}
	if p, ok := fake.Protection("owner/repo", "main"); !ok || p.RequiredStatusChecks.Checks[0].Context != "jiv/claim" {
		t.Fatalf("fake accessor = %+v (present: %v)", p, ok)
	}
	// Branch names with slashes resolve to the right key (GitHub treats
	// everything after /branches/ as the branch).
	resp, err = getProtection(fake, "owner/repo", "feature/x")
	if err != nil {
		t.Fatalf("get slashed branch: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("slashed branch: status = %d, want 404", resp.StatusCode)
	}

	calls := fake.ProtectionCalls()
	if len(calls) != 4 ||
		calls[0].Method != "GET" || calls[1].Method != "PUT" || calls[2].Method != "GET" || calls[3].Method != "GET" || calls[3].Branch != "feature/x" {
		t.Fatalf("calls = %+v, want GET/PUT/GET on main then GET on feature/x", calls)
	}
	for _, c := range calls[:3] {
		if c.Repo != "owner/repo" || c.Branch != "main" {
			t.Fatalf("call = %+v, want owner/repo main", c)
		}
	}
}

func TestProtectionRejectsInvalidPayloads(t *testing.T) {
	fake := New()
	defer fake.Close()

	cases := map[string]struct {
		body   string
		status int
	}{
		"missing required_status_checks": {
			body:   `{"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}`,
			status: http.StatusUnprocessableEntity,
		},
		"empty checks": {
			body:   `{"required_status_checks":{"strict":false,"checks":[]},"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}`,
			status: http.StatusUnprocessableEntity,
		},
		"missing enforce_admins": {
			body:   `{"required_status_checks":{"strict":false,"checks":[{"context":"jiv/claim"}]},"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}`,
			status: http.StatusUnprocessableEntity,
		},
		"unknown field": {
			body:   `{"required_status_checks":{"strict":false,"checks":[{"context":"jiv/claim"}]},"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":false,"allow_deletions":false,"bogus":1}`,
			status: http.StatusBadRequest,
		},
	}
	for name, c := range cases {
		resp, err := putProtection(fake, "owner/repo", "main", c.body)
		if err != nil {
			t.Fatalf("%s: put: %v", name, err)
		}
		if resp.StatusCode != c.status {
			t.Errorf("%s: status = %d, want %d", name, resp.StatusCode, c.status)
		}
		resp.Body.Close()
	}
	if calls := fake.ProtectionCalls(); len(calls) != 0 {
		t.Fatalf("invalid payloads recorded %d calls, want 0", len(calls))
	}
}

func TestProtectionInjectedError(t *testing.T) {
	fake := New()
	defer fake.Close()
	fake.SetError(http.StatusForbidden)

	body := `{"required_status_checks":{"strict":false,"checks":[{"context":"jiv/claim"}]},"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":false,"allow_deletions":false}`
	resp, err := putProtection(fake, "owner/repo", "main", body)
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if calls := fake.ProtectionCalls(); len(calls) != 0 {
		t.Fatalf("failed requests recorded %d calls, want 0", len(calls))
	}
}

func TestSeedProtectionShape(t *testing.T) {
	// SeedProtection lets tests stage pre-existing protection (GET shape).
	fake := New()
	defer fake.Close()
	reviews := json.RawMessage(`{"required_approving_review_count":1}`)
	fake.SeedProtection("owner/repo", "main", Protection{
		RequiredStatusChecks: &RequiredStatusChecks{
			Checks: []StatusCheck{{Context: "ci/test"}},
		},
		EnforceAdmins:              Enabled{Enabled: true},
		RequiredPullRequestReviews: &reviews,
	})
	resp, err := getProtection(fake, "owner/repo", "main")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.Contains(string(b), `"required_approving_review_count":1`) {
		t.Fatalf("seeded reviews lost: %s", b)
	}
}

