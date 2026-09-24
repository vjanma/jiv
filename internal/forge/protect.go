// Branch-protection automation (WS8.2): require the jiv check run as a
// status check on the durable branch. The check run's Name is the stable
// context branch protection keys on; the FR-508 summary rides as the
// check-run output title. The client mirrors LiveChecksClient and runs only
// against the githubfake double in tests — never live GitHub.
package forge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"jiv.dev/jiv/internal/errs"
)

// CheckName is the stable check-run name and branch-protection context.
// Protection requires this context; the verdict summary is delivered as the
// check run's output title (spec line 721 wording rules).
const CheckName = "jiv/claim"

// StatusCheck is one required-check entry.
type StatusCheck struct {
	Context string `json:"context"`
}

// RequiredStatusChecks mirrors the protection object jiv reads and writes.
type RequiredStatusChecks struct {
	Strict bool          `json:"strict"`
	Checks []StatusCheck `json:"checks"`
}

// Enabled is GitHub's boolean-as-object shape on the GET side.
type Enabled struct {
	Enabled bool `json:"enabled"`
}

// BranchProtection is the protection as the forge reports it (GET shape).
// required_pull_request_reviews and restrictions are carried as raw JSON:
// jiv does not model them and must round-trip them untouched.
type BranchProtection struct {
	RequiredStatusChecks       *RequiredStatusChecks `json:"required_status_checks"`
	EnforceAdmins              Enabled               `json:"enforce_admins"`
	RequiredPullRequestReviews json.RawMessage       `json:"required_pull_request_reviews,omitempty"`
	Restrictions               json.RawMessage       `json:"restrictions,omitempty"`
	AllowForcePushes           *Enabled              `json:"allow_force_pushes,omitempty"`
	AllowDeletions             *Enabled              `json:"allow_deletions,omitempty"`
}

// ProtectionUpdate is the PUT wire shape (GitHub takes bare booleans here).
type ProtectionUpdate struct {
	RequiredStatusChecks       *RequiredStatusChecks `json:"required_status_checks"`
	EnforceAdmins              bool                  `json:"enforce_admins"`
	RequiredPullRequestReviews json.RawMessage       `json:"required_pull_request_reviews"`
	Restrictions               json.RawMessage       `json:"restrictions"`
	AllowForcePushes           bool                  `json:"allow_force_pushes"`
	AllowDeletions             bool                  `json:"allow_deletions"`
}

// ProtectionSpec describes the wanted gate state for one branch.
type ProtectionSpec struct {
	Repo   string // "owner/name"
	Branch string
	// CheckContext is the required check's name; empty means CheckName.
	CheckContext string
	// Strict makes the branch require the head be up to date.
	Strict bool
	// EnforceAdmins applies the rules to administrators. Tighten-only: an
	// existing true is never relaxed.
	EnforceAdmins bool
}

func (s ProtectionSpec) Context() string {
	if s.CheckContext == "" {
		return CheckName
	}
	return s.CheckContext
}

func (s ProtectionSpec) validate() error {
	if s.Repo == "" || !strings.Contains(s.Repo, "/") || strings.HasPrefix(s.Repo, "/") || strings.HasSuffix(s.Repo, "/") {
		return errs.New("E_SCHEMA", "the forge repository must be owner/name", s.Repo,
			"branch protection is scoped to a repository on a forge; give the owner and the name", "jiv forge protect --repo owner/name --branch main")
	}
	if s.Branch == "" {
		return errs.New("E_SCHEMA", "the durable branch is required", "",
			"the required check is attached to a branch, typically the durable line", "jiv forge protect --repo owner/name --branch main")
	}
	if s.Context() == "" {
		return errs.New("E_SCHEMA", "the check context is required", "",
			"the required status check names the check run to wait for", "jiv forge protect --repo owner/name --branch main --context "+CheckName)
	}
	return nil
}

// ProtectionClient is the forge seam for branch protection.
type ProtectionClient interface {
	// GetProtection returns nil, nil when the branch is unprotected (404).
	GetProtection(ctx context.Context, repo, branch string) (*BranchProtection, error)
	PutProtection(ctx context.Context, repo, branch string, up ProtectionUpdate) error
}

// LiveProtectionClient speaks the forge's branch-protection API.
type LiveProtectionClient struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func (c *LiveProtectionClient) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// protectionURL builds the endpoint; the branch may contain slashes, so
// segments are escaped individually.
func protectionURL(base, repo, branch string) string {
	var b strings.Builder
	b.WriteString(strings.TrimSuffix(base, "/"))
	b.WriteString("/repos/")
	b.WriteString(repo)
	b.WriteString("/branches/")
	for i, seg := range strings.Split(branch, "/") {
		if i > 0 {
			b.WriteString("/")
		}
		b.WriteString(urlPathEscape(seg))
	}
	b.WriteString("/protection")
	return b.String()
}

func urlPathEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "%", "%25"), " ", "%20")
}

func (c *LiveProtectionClient) GetProtection(_ context.Context, repo, branch string) (*BranchProtection, error) {
	req, err := http.NewRequest(http.MethodGet, protectionURL(c.BaseURL, repo, branch), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot read branch protection — a gate that cannot be read cannot be trusted to hold",
			"check the forge API base URL and credentials")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, forgeHTTPError(resp)
	}
	var p BranchProtection
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return nil, errs.Wrap(err, "E_INTERNAL", "unparsable branch protection — the forge answered but the body is not the documented shape",
			"")
	}
	return &p, nil
}

func (c *LiveProtectionClient) PutProtection(_ context.Context, repo, branch string, up ProtectionUpdate) error {
	body, err := json.Marshal(up)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPut, protectionURL(c.BaseURL, repo, branch), strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client().Do(req)
	if err != nil {
		return errs.Wrap(err, "E_HOST_UNREACHABLE", "cannot write branch protection — a gate that cannot be written is not a gate",
			"check the forge API base URL and credentials")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return forgeHTTPError(resp)
	}
	return nil
}

// forgeHTTPError turns a forge error response into a named teaching error.
func forgeHTTPError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	snippet := strings.TrimSpace(string(b))
	if snippet == "" {
		snippet = http.StatusText(resp.StatusCode)
	}
	return errs.Newf("E_HOST_UNREACHABLE", "the forge refused the request",
		"fix the credential or the repository state and retry; the branch is not gated until this succeeds",
		"", "status %d: %s", resp.StatusCode, snippet)
}

// hasContext reports whether the required checks already contain ctxName.
func hasContext(checks []StatusCheck, ctxName string) bool {
	for _, c := range checks {
		if c.Context == ctxName {
			return true
		}
	}
	return false
}

// rawOrNull makes PUT round-trip unmodeled settings verbatim: a nil raw
// message becomes JSON null (the forge's "no restriction" reading) rather
// than being omitted, so the forge never infers defaults for them.
func rawOrNull(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("null")
	}
	return raw
}

// EnsureProtection converges the branch's protection onto the spec and
// reports whether a write was needed. Additive and tighten-only: the
// required check is added to the existing set, other required checks are
// kept, review requirements and restrictions are round-tripped verbatim,
// strict and enforce-admins are never downgraded. When the branch already
// matches, the forge is not written at all.
func EnsureProtection(ctx context.Context, c ProtectionClient, spec ProtectionSpec) (bool, error) {
	if err := spec.validate(); err != nil {
		return false, err
	}
	cur, err := c.GetProtection(ctx, spec.Repo, spec.Branch)
	if err != nil {
		return false, err
	}

	ctxName := spec.Context()
	checks := []StatusCheck{{Context: ctxName}}
	strict := spec.Strict
	enforce := spec.EnforceAdmins
	up := ProtectionUpdate{AllowForcePushes: false, AllowDeletions: false}
	if cur != nil {
		if cur.RequiredStatusChecks != nil {
			strict = strict || cur.RequiredStatusChecks.Strict
			for _, ck := range cur.RequiredStatusChecks.Checks {
				if ck.Context != ctxName {
					checks = append(checks, ck)
				}
			}
		}
		enforce = enforce || cur.EnforceAdmins.Enabled
		up.RequiredPullRequestReviews = rawOrNull(cur.RequiredPullRequestReviews)
		up.Restrictions = rawOrNull(cur.Restrictions)
	} else {
		up.RequiredPullRequestReviews = json.RawMessage("null")
		up.Restrictions = json.RawMessage("null")
	}

	converged := cur != nil &&
		cur.RequiredStatusChecks != nil &&
		hasContext(cur.RequiredStatusChecks.Checks, ctxName) &&
		cur.RequiredStatusChecks.Strict == strict &&
		cur.EnforceAdmins.Enabled == enforce
	if converged {
		return false, nil
	}
	up.RequiredStatusChecks = &RequiredStatusChecks{Strict: strict, Checks: checks}
	up.EnforceAdmins = enforce
	if err := c.PutProtection(ctx, spec.Repo, spec.Branch, up); err != nil {
		return false, err
	}
	return true, nil
}
