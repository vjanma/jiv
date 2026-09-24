package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"jiv.dev/jiv/internal/errs"
)

// CheckRunInput is the create-check-run payload sent to the forge's Checks
// API (the githubfake double validates this exact wire shape).
type CheckRunInput struct {
	Name       string         `json:"name"`
	HeadSHA    string         `json:"head_sha"`
	Status     string         `json:"status"`
	Conclusion string         `json:"conclusion,omitempty"`
	Output     CheckRunOutput `json:"output"`
}

// CheckRunOutput is the check run's rendered output.
type CheckRunOutput struct {
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// Deliver maps a check outcome onto the check run to create. The check
// run's Name is the stable context branch protection requires (CheckName);
// the spec pins the summary to the title (line 721): "delivered as a Check
// Run with the summary as the title". A merged event lands the run on the
// merge commit when one is given, else on the head. Pending (route) stays
// in_progress with no conclusion so a routed PR never silently reads as
// green; anything unrecognized fails closed.
func Deliver(req CheckRequest, resp CheckResponse) CheckRunInput {
	in := CheckRunInput{
		Name:    CheckName,
		HeadSHA: req.HeadCommit,
		Output:  CheckRunOutput{Title: resp.Summary, Summary: resp.Summary},
	}
	if req.Event == EventMerged && req.MergeCommit != "" {
		in.HeadSHA = req.MergeCommit
	}
	switch resp.State {
	case StateSuccess:
		in.Status, in.Conclusion = "completed", "success"
	case StatePending:
		in.Status = "in_progress"
	default:
		in.Status, in.Conclusion = "completed", "failure"
	}
	return in
}

// ChecksClient is the GitHub Checks API seam. Production wiring uses
// LiveChecksClient; tests use recording doubles or the githubfake httptest
// harness — never live GitHub.
type ChecksClient interface {
	CreateCheckRun(ctx context.Context, repo string, in CheckRunInput) error
}

// LiveChecksClient posts check runs to a GitHub-compatible Checks API.
type LiveChecksClient struct {
	// BaseURL is the API root (https://api.github.com for the real forge).
	BaseURL string
	// Token is the credential presented as a bearer token. Never logged.
	Token string
	// HTTP is the client used; nil means http.DefaultClient.
	HTTP *http.Client
}

// CreateCheckRun posts one check run. Failures surface as named errors —
// a swallowed delivery failure would leave a PR waiting forever.
func (c *LiveChecksClient) CreateCheckRun(ctx context.Context, repo string, in CheckRunInput) error {
	body, err := json.Marshal(in)
	if err != nil {
		return errs.Wrap(err, "E_INTERNAL", "cannot encode the check run", "")
	}
	url := fmt.Sprintf("%s/repos/%s/check-runs", strings.TrimSuffix(c.BaseURL, "/"), repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot build the check-run request", "")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return errs.New("E_HOST_UNREACHABLE", "cannot reach the forge Checks API", err.Error(),
			"the check-run POST failed before an answer arrived", "check network access and the API base URL")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return errs.New("E_HOST_UNREACHABLE", "the forge rejected the check run",
			fmt.Sprintf("POST %s returned %d: %s", url, resp.StatusCode, strings.TrimSpace(string(snippet))),
			"check the token's repo scope and the check-run payload", "")
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}
