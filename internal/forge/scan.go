// The SC-05 detection scan (WS8.2): walk the durable line, classify every
// commit against the ledger, and surface merges that were not covered by a
// trailer'd admitted claim. Branch protection makes the gate the path of
// least resistance; the scan makes any bypass visible. SC-05 is stated in
// Draft 0.2 as measured by exactly this: scanning durable-line commits for
// trailers and matching admissions.
//
// Classifications:
//   - admitted      — a Jiv-Claim trailer names an admitted claim, or an
//     admission in the ledger records this exact commit (squash merges
//     rewrite messages; the ledger is the authority — Article I).
//   - unclaimed     — no trailer and no recorded admission: merged outside
//     the gate.
//   - unknown_claim — a trailer naming a claim the ledger does not have.
//   - not_admitted  — the claim exists but never reached admission; when it
//     was denied, the finding names the unmet rules (FR-508 discipline).
//
// Git and ledger sit behind seams so the classification is testable without
// a repository; adapters wire the real git content store and graph.
package forge

import (
	"context"
	"fmt"
	"strings"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
)

// ScanCommit is one durable-line commit: sha plus raw message (trailers
// live in the message).
type ScanCommit struct {
	SHA     string
	Message string
}

// ClaimLedgerState is what the scan needs to know about a claim.
type ClaimLedgerState struct {
	Exists bool
	// State is the claim's lifecycle state (admitted, recorded, denied...).
	State string
	// PolicyRef is the latest admission's policy as name@version.
	PolicyRef string
	Tier      string
	// Decision is the latest admission's decision (admit/deny/route).
	Decision string
	// Unmet is the deny admission's named unmet rules.
	Unmet []string
	// AdmitCommit is the commit the admit-decision admission produced.
	AdmitCommit string
}

// CommitAdmission is a recorded admission matching a commit sha.
type CommitAdmission struct {
	Found      bool
	ClaimID    string
	PolicyRef  string
}

// ScanGit is the durable-line seam (implemented by the git content store).
type ScanGit interface {
	// DurableCommits lists the durable ref's first-parent commits, oldest
	// first, stopping at since (exclusive) when non-empty.
	DurableCommits(durableRef, since string) ([]ScanCommit, error)
}

// ScanLedger is the ledger seam for claim states and commit admissions.
type ScanLedger interface {
	ClaimState(ctx context.Context, claimID string) (ClaimLedgerState, error)
	AdmissionByCommit(ctx context.Context, commit string) (CommitAdmission, error)
}

// Classification values for ScanFinding.Classification.
const (
	ClassAdmitted     = "admitted"
	ClassUnclaimed    = "unclaimed"
	ClassUnknownClaim = "unknown_claim"
	ClassNotAdmitted  = "not_admitted"
)

// ScanFinding is one durable-line commit that lacks a trailer'd admitted
// claim. Unmet is always a list (parity with CheckResponse.Unmet); Detail
// names the commit, the claim (when there is one), and the unmet rules per
// FR-508.
type ScanFinding struct {
	Commit         string   `json:"commit"`
	Classification string   `json:"classification"`
	Claim          string   `json:"claim,omitempty"`
	Detail         string   `json:"detail"`
	Unmet          []string `json:"unmet"`
}

// ScanResult is the scan's outcome over one durable ref.
type ScanResult struct {
	DurableRef string        `json:"durable_ref"`
	Since      string        `json:"since,omitempty"`
	Commits    int           `json:"commits"`
	Admitted   int           `json:"admitted"`
	Findings   []ScanFinding `json:"findings"`
}

// Clean reports whether every scanned commit is covered by an admitted
// claim. An empty range is clean.
func (r ScanResult) Clean() bool { return len(r.Findings) == 0 }

// Summary is the SC-05 failure summary; empty on a clean line. Per-finding
// details carry the named unmet rules (FR-508).
func (r ScanResult) Summary() string {
	if r.Clean() {
		return ""
	}
	return fmt.Sprintf("scanned %d durable-line commits on %s: %d lack a trailer'd admitted claim (SC-05)",
		r.Commits, r.DurableRef, len(r.Findings))
}

// classifyDurableCommit decides one commit against the ledger seam. It is a
// pure function of its arguments.
func classifyDurableCommit(ctx context.Context, c ScanCommit, l ScanLedger) (*ScanFinding, bool, error) {
	claimID := claimFromTrailer(c.Message)
	short := c.SHA
	if len(short) > 12 {
		short = short[:12]
	}
	if claimID != "" {
		st, err := l.ClaimState(ctx, claimID)
		if err != nil {
			return nil, false, err
		}
		switch {
		case !st.Exists:
			return &ScanFinding{
				Commit:         c.SHA,
				Classification: ClassUnknownClaim,
				Claim:          claimID,
				Detail: fmt.Sprintf("Jiv-Claim %s on durable-line commit %s is not in the ledger — no policy admission covers this merge (FR-503)",
					claimID, short),
				Unmet: []string{"no policy admission covers this merge"},
			}, false, nil
		case st.State == "admitted":
			return nil, true, nil
		case st.Decision == "deny":
			return &ScanFinding{
				Commit:         c.SHA,
				Classification: ClassNotAdmitted,
				Claim:          claimID,
				Detail: fmt.Sprintf("claim %s denied under policy %s (tier %s): unmet %s — durable-line commit %s merged without an admitted claim (FR-503)",
					claimID, st.PolicyRef, st.Tier, strings.Join(st.Unmet, "; "), short),
				Unmet: st.Unmet,
			}, false, nil
		default:
			tail := ""
			if st.PolicyRef != "" {
				tail = " under policy " + st.PolicyRef
			}
			return &ScanFinding{
				Commit:         c.SHA,
				Classification: ClassNotAdmitted,
				Claim:          claimID,
				Detail: fmt.Sprintf("claim %s is %s%s but not admitted — durable-line commit %s merged without an admitted claim (FR-503)",
					claimID, st.State, tail, short),
				Unmet: []string{"an admitted claim is required on the durable line"},
			}, false, nil
		}
	}
	// No trailer: the ledger is the authority (Article I). A recorded
	// admission for this exact commit means the merge was gated even if a
	// forge merge strategy rewrote the message.
	ca, err := l.AdmissionByCommit(ctx, c.SHA)
	if err != nil {
		return nil, false, err
	}
	if ca.Found {
		return nil, true, nil
	}
	return &ScanFinding{
		Commit:         c.SHA,
		Classification: ClassUnclaimed,
		Detail: fmt.Sprintf("durable-line commit %s carries no Jiv-Claim trailer and no recorded admission — merged outside the policy gate (FR-503)",
			short),
		Unmet: []string{"admitted claim required on the durable line"},
	}, false, nil
}

// ScanDurableLine walks the durable ref's first-parent commits, oldest
// first, and classifies each. Since (a commit sha) stops the walk at that
// commit, exclusive — use it to skip pre-jiv history the scan should not
// flag as new bypasses.
func ScanDurableLine(ctx context.Context, g ScanGit, l ScanLedger, durableRef, since string) (ScanResult, error) {
	res := ScanResult{DurableRef: durableRef, Since: since, Findings: []ScanFinding{}}
	commits, err := g.DurableCommits(durableRef, since)
	if err != nil {
		return res, err
	}
	res.Commits = len(commits)
	for _, c := range commits {
		finding, admitted, err := classifyDurableCommit(ctx, c, l)
		if err != nil {
			return res, err
		}
		if admitted {
			res.Admitted++
			continue
		}
		res.Findings = append(res.Findings, *finding)
	}
	return res, nil
}

// GitDurable adapts the git content store to ScanGit: it walks the durable
// ref's first-parent line (merge commits surface once, at the merge point).
type GitDurable struct {
	Repo *gitstore.Repo
}

func (d GitDurable) DurableCommits(durableRef, since string) ([]ScanCommit, error) {
	rangeSpec := durableRef
	if since != "" {
		rangeSpec = since + ".." + durableRef
	}
	out, err := d.Repo.Git("rev-list", "--first-parent", "--reverse", rangeSpec)
	if err != nil {
		return nil, errs.Wrap(err, "E_NOT_FOUND", "cannot read the durable line "+rangeSpec,
			"check the ref name; the scan reads the first-parent line so a merge surfaces once, at the merge point — jiv forge scan --durable-ref refs/heads/main")
	}
	commits := []ScanCommit{}
	for _, sha := range strings.Fields(out) {
		msg, err := d.Repo.CommitMessage(sha)
		if err != nil {
			return nil, errs.Wrap(err, "E_NOT_FOUND", "cannot read the message of commit "+sha,
				"the durable line named a commit the content store cannot read")
		}
		commits = append(commits, ScanCommit{SHA: sha, Message: msg})
	}
	return commits, nil
}

// fm is a decoded JSON object with typed accessors, mirroring the graph
// package's private jm helpers at the forge seam: Node.Pred hands out a
// plain map, and schema validation has already run by the time these read
// optional fields.
type fm map[string]any

func (m fm) str(k string) string {
	s, _ := m[k].(string)
	return s
}

func (m fm) obj(k string) fm {
	o, _ := m[k].(map[string]any)
	return fm(o)
}

func (m fm) strs(k string) []string {
	a, _ := m[k].([]any)
	var out []string
	for _, v := range a {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (m fm) num(k string) float64 {
	v, _ := m[k].(float64)
	return v
}

func (m fm) has(k string) bool {
	_, ok := m[k]
	return ok
}

// predOf reads a node's predicate as fm.
func predOf(n *graph.Node) fm { return fm(n.Pred()) }

// GraphLedger adapts the graph to ScanLedger. Unknown ids read as absent
// claims (E_NOT_FOUND), and a trailer naming a non-claim node reads as an
// unknown claim: the finding says what the ledger can prove, nothing more.
type GraphLedger struct {
	G *graph.Graph
}

func (l GraphLedger) ClaimState(ctx context.Context, claimID string) (ClaimLedgerState, error) {
	n, err := l.G.Get(ctx, claimID)
	if err != nil {
		if errs.Is(err, "E_NOT_FOUND") {
			return ClaimLedgerState{}, nil
		}
		return ClaimLedgerState{}, err
	}
	if n.Kind != "claim" {
		return ClaimLedgerState{}, nil
	}
	st := ClaimLedgerState{Exists: true}
	state, err := l.G.ClaimState(ctx, claimID)
	if err != nil {
		return ClaimLedgerState{}, err
	}
	st.State = state
	adms, err := l.G.AdmissionsFor(ctx, claimID)
	if err != nil {
		return ClaimLedgerState{}, err
	}
	if len(adms) == 0 {
		return st, nil
	}
	// The latest admission decides the wording (re-admissions supersede).
	last := adms[len(adms)-1]
	p := predOf(last)
	if pol := p.obj("policy"); pol.has("name") {
		st.PolicyRef = fmt.Sprintf("%s@%d", pol.str("name"), int64(pol.num("version")))
		st.Tier = pol.str("tier")
	}
	st.Decision = p.str("decision")
	switch st.Decision {
	case "admit":
		st.AdmitCommit = p.obj("produced").obj("commit").str("value")
	case "deny":
		st.Unmet = p.strs("unmet")
	}
	return st, nil
}

func (l GraphLedger) AdmissionByCommit(ctx context.Context, commit string) (CommitAdmission, error) {
	out := CommitAdmission{}
	err := l.G.Scan(ctx, "admission", func(n *graph.Node) error {
		p := predOf(n)
		if out.Found || p.obj("produced").obj("commit").str("value") != commit {
			return nil
		}
		ids, err := l.G.Outgoing(ctx, n.ID, "admits")
		if err != nil {
			return err
		}
		claimID := ""
		if len(ids) > 0 {
			claimID = ids[0]
		}
		out = CommitAdmission{Found: true, ClaimID: claimID, PolicyRef: policyRef(p.obj("policy"))}
		return nil
	})
	return out, err
}

// policyRef renders the admission policy as name@version ("default@0").
func policyRef(pol fm) string {
	if !pol.has("name") {
		return ""
	}
	return fmt.Sprintf("%s@%d", pol.str("name"), int64(pol.num("version")))
}
