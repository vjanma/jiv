package verbs

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/repo"
)

// VerifyIn is the input of jiv verify (FR-401..406).
type VerifyIn struct {
	Claims  []string `json:"claims,omitempty"`
	Checks  []string `json:"checks,omitempty"`
	Wait    bool     `json:"wait,omitempty"`
	Timeout string   `json:"timeout,omitempty"`
}

// VerifyOut is the output of jiv verify.
type VerifyOut struct {
	Policy   PolicyRef           `json:"policy"`
	PerClaim []ClaimVerification `json:"per_claim"`
}

// ClaimVerification is one claim's verification result.
type ClaimVerification struct {
	Claim     string       `json:"claim"`
	Tier      string       `json:"tier"`
	Required  []string     `json:"required"`
	Receipts  []ReceiptOut `json:"receipts"`
	MemoHits  int          `json:"memo_hits"`
	Gaps      []GapOut     `json:"gaps"`
	GapsEmpty string       `json:"gaps_empty_because,omitempty"`
	State     string       `json:"state"`
}

// ReceiptOut summarizes a receipt.
type ReceiptOut struct {
	Receipt    string    `json:"receipt"`
	Check      string    `json:"check"`
	Version    string    `json:"check_version"`
	Verifier   string    `json:"verifier"`
	FinalState string    `json:"final_state"`
	Status     string    `json:"status"`
	Policy     PolicyRef `json:"policy"`
	MemoKey    string    `json:"memo_key"`
	Executions int       `json:"executions"`
	Reused     bool      `json:"reused"`
	Evidence   []string  `json:"evidence"`
	Issued     string    `json:"issued"`
	Expires    string    `json:"expires"`
	// Redacted marks a position the caller may not see (FR-703); it is
	// never set outside the why walk and never renders as a field.
	Redacted bool `json:"-"`
}

// GapOut names a required check with no usable receipt and why.
type GapOut struct {
	Check  string `json:"check"`
	Reason string `json:"reason"`
}

const exVerify = `jiv verify <claim-id> --wait`

var verifyVerb = action.Verb[VerifyIn, VerifyOut]{
	Name:    "verify",
	Summary: "Run or reuse the policy's required checks for one or more claims and record signed receipts.",
	Example: exVerify,
	Run:     runVerify,
}

func runVerify(c *action.Call, in VerifyIn) (VerifyOut, error) {
	r, ctx, err := env(c)
	if err != nil {
		return VerifyOut{}, err
	}
	if len(in.Claims) == 0 {
		return VerifyOut{}, errs.New("E_SCHEMA", "at least one claim is required", "claims: []", "verify runs the policy's checks over a claim (FR-401)", exVerify)
	}
	pol, err := r.Policy()
	if err != nil {
		return VerifyOut{}, err
	}
	if _, err := ensurePolicyNode(ctx, r, pol); err != nil {
		return VerifyOut{}, err
	}
	timeout := 10 * time.Minute
	if in.Timeout != "" {
		d, err := policy.ParseDuration(in.Timeout)
		if err != nil {
			return VerifyOut{}, err
		}
		timeout = d
	}
	out := VerifyOut{Policy: policyRef(pol, ""), PerClaim: []ClaimVerification{}}
	for _, ref := range in.Claims {
		cl, err := resolveNode(ctx, r, ref, "claim")
		if err != nil {
			return VerifyOut{}, err
		}
		cv, err := verifyClaim(ctx, r, pol, cl, in.Checks, timeout)
		if err != nil {
			return VerifyOut{}, err
		}
		out.PerClaim = append(out.PerClaim, cv)
	}
	return out, nil
}

// checkVerifier is one check's verifier adapter: the shell verifier (T-31)
// or the CI wrapper (T-32). The adapter runs the check and signs the
// receipt — the core never signs for a verifier (Article IV).
type checkVerifier interface {
	ID() string
	Kind() string
	Version() (string, digest.Digest)
	InputName() string
	Run(ctx context.Context, tree digest.Digest, claimID string) (map[string]any, error)
}

// verifyClaim is the verification engine (T-31) for one claim.
func verifyClaim(ctx context.Context, r *repo.Repo, pol *policy.Policy, cl *graph.Node, only []string, timeout time.Duration) (ClaimVerification, error) {
	tier, _, _, err := classifyClaim(r.Git, pol, cl)
	if err != nil {
		return ClaimVerification{}, err
	}
	cv := ClaimVerification{Claim: cl.ID, Tier: tier.Name, Required: []string{}, Receipts: []ReceiptOut{}, Gaps: []GapOut{}}
	cand, err := cl.SubjectDigest()
	if err != nil {
		return cv, errs.Internal(err)
	}
	producer, _ := cl.Pred()["producer"].(map[string]any)
	producerID := str(producer["agent_id"])
	model, _ := producer["model_asserted"].(map[string]any)
	producerFamily := str(model["family"])

	stopped := ""
	for _, req := range tier.RequiredChecks() {
		cv.Required = append(cv.Required, req.Check)
		if len(only) > 0 && !contains(only, req.Check) {
			cv.Gaps = append(cv.Gaps, GapOut{Check: req.Check, Reason: "not requested: --check limited this run"})
			continue
		}
		if stopped != "" {
			cv.Gaps = append(cv.Gaps, GapOut{Check: req.Check, Reason: "not-run: stopped after permanent failure of " + stopped + " (FR-406)"})
			continue
		}
		v, err := verifierForCheck(r, req.Check, timeout)
		if err != nil {
			return cv, err
		}
		if v.ID() == producerID {
			return cv, errs.New("E_SELF_VERIFY", "verifier identity equals the producer identity", v.ID(), "Article IV", "")
		}
		version, scriptDigest := v.Version()
		inputs, err := receiptInputs(r.Git, req, cand, scriptDigest, v.InputName())
		if err != nil {
			return cv, err
		}
		memo, err := graph.MemoKey(req.Check, version, inputs)
		if err != nil {
			return cv, errs.Internal(err)
		}
		prior, err := r.Graph.MemoReceipts(ctx, memo)
		if err != nil {
			return cv, err
		}
		// Does a receipt for this claim already settle the check?
		var mine *graph.Node
		var passElsewhere, permanentElsewhere *graph.Node
		inconclusive := 0
		var priorExecs []any
		for _, p := range prior {
			pp := p.Pred()
			execs, _ := pp["executions"].([]any)
			if len(execs) > len(priorExecs) {
				priorExecs = execs
			}
			final := str(pp["final_state"])
			attests := p.SubjectNodeID() == cl.ID
			switch final {
			case "pass":
				if attests && r.Graph.ReceiptStatus(p) == "pass" {
					mine = p
				} else if !attests {
					passElsewhere = p
				}
			case "check-failure", "policy-denial":
				if attests {
					mine = p
				} else {
					permanentElsewhere = p
				}
			case "timeout", "infrastructure-error":
				inconclusive++
			}
		}
		if mine != nil {
			cv.Receipts = append(cv.Receipts, receiptOut(r, mine, true))
			cv.MemoHits++
			if isPermanent(str(mine.Pred()["final_state"])) {
				stopped = req.Check
			}
			continue
		}
		reuse := passElsewhere
		if reuse == nil {
			reuse = permanentElsewhere
		}
		var execs []map[string]any
		var final string
		if reuse != nil {
			// Memo hit: no re-execution; a fresh receipt attests this claim (D-22).
			for _, e := range priorExecsOf(reuse) {
				execs = append(execs, e)
			}
			final = str(reuse.Pred()["final_state"])
			cv.MemoHits++
		} else {
			if inconclusive > pol.MaxInconclusive() {
				cv.Gaps = append(cv.Gaps, GapOut{Check: req.Check, Reason: fmt.Sprintf("retry budget exhausted: %d inconclusive executions, policy allows %d retries (FR-405)", inconclusive, pol.MaxInconclusive())})
				continue
			}
			for _, e := range priorExecs {
				if m, ok := e.(map[string]any); ok {
					execs = append(execs, m)
				}
			}
			ex, err := v.Run(ctx, cand, cl.ID)
			if err != nil {
				return cv, err
			}
			execs = append(execs, ex)
			final = str(ex["state"])
		}
		rc, err := writeReceipt(ctx, r, pol, cl, v, req, version, inputs, memo, execs, final, producerFamily)
		if err != nil {
			return cv, err
		}
		cv.Receipts = append(cv.Receipts, receiptOut(r, rc, reuse != nil))
		if isPermanent(final) {
			stopped = req.Check
		} else if final != "pass" {
			cv.Gaps = append(cv.Gaps, GapOut{Check: req.Check, Reason: "inconclusive: " + final + "; rerun jiv verify to retry with a fresh execution id (FR-405)"})
		}
	}
	if len(cv.Gaps) == 0 {
		cv.GapsEmpty = "every required check has a usable receipt"
	}
	cv.State = claimVerificationState(cv, pol)
	return cv, nil
}

func claimVerificationState(cv ClaimVerification, pol *policy.Policy) string {
	passed := map[string]bool{}
	for _, rc := range cv.Receipts {
		if rc.Status == "pass" {
			passed[rc.Check] = true
		}
		if isPermanent(rc.FinalState) {
			return "denied under policy " + pol.Ref() + ": " + rc.Check + " " + rc.FinalState
		}
	}
	for _, req := range cv.Required {
		if !passed[req] {
			return "verifying under policy " + pol.Ref() + ": " + req + " has no pass receipt"
		}
	}
	return "verified under policy " + pol.Ref()
}

func isPermanent(state string) bool { return state == "check-failure" || state == "policy-denial" }

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

func priorExecsOf(n *graph.Node) []map[string]any {
	var out []map[string]any
	if execs, ok := n.Pred()["executions"].([]any); ok {
		for _, e := range execs {
			if m, ok := e.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

func writeReceipt(ctx context.Context, r *repo.Repo, pol *policy.Policy, cl *graph.Node, v checkVerifier, req policy.CheckReq,
	version string, inputs []map[string]any, memo string, execs []map[string]any, final, producerFamily string) (*graph.Node, error) {
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return nil, errs.Internal(err)
	}
	now := r.Now()
	pred := map[string]any{
		"verifier":    map[string]any{"id": v.ID(), "kind": v.Kind()},
		"check":       map[string]any{"id": req.Check, "version": version, "tier": req.Cost(), "inputs": inputs},
		"memo_key":    memo,
		"policy":      map[string]any{"name": pol.Name, "version": pol.Version},
		"executions":  execs,
		"final_state": final,
		"issued":      rfc3339(now),
		"expires":     rfc3339(now.Add(pol.EvidenceTTL())),
		"nonce":       hex.EncodeToString(nonce),
	}
	if producerFamily != "" {
		pred["producer_model_family"] = producerFamily
	}
	signer, err := r.Signer(v.ID())
	if err != nil {
		return nil, err
	}
	return r.Graph.Write(ctx, signer, "receipt", []map[string]any{graph.SubjectOfNode("claim", cl.ID)}, pred)
}

func receiptOut(r *repo.Repo, n *graph.Node, reused bool) ReceiptOut {
	p := n.Pred()
	chk, _ := p["check"].(map[string]any)
	ver, _ := p["verifier"].(map[string]any)
	polm, _ := p["policy"].(map[string]any)
	execs, _ := p["executions"].([]any)
	var evidence []string
	for _, e := range execs {
		if m, ok := e.(map[string]any); ok {
			if evs, ok := m["evidence"].([]any); ok {
				for _, ev := range evs {
					if em, ok := ev.(map[string]any); ok {
						evidence = append(evidence, str(em["kind"])+":"+str(em["value"]))
					}
				}
			}
		}
	}
	version := 0
	if f, ok := polm["version"].(float64); ok {
		version = int(f)
	}
	return ReceiptOut{
		Receipt: n.ID, Check: str(chk["id"]), Version: str(chk["version"]), Verifier: str(ver["id"]),
		FinalState: str(p["final_state"]), Status: r.Graph.ReceiptStatus(n),
		Policy: PolicyRef{Name: str(polm["name"]), Version: version}, MemoKey: str(p["memo_key"]),
		Executions: len(execs), Reused: reused, Evidence: orEmpty(evidence), Issued: str(p["issued"]), Expires: str(p["expires"]),
	}
}

// ---- shell verifier adapter ----

// receiptInputs builds the receipt's declared input digests (FR-402). When
// the policy declares inputs for the check, the receipt carries the digests
// of just those paths; otherwise it carries the whole candidate tree, the
// default. The digest set is what the memo key covers, so a base move that
// leaves the declared inputs unchanged reuses memoized executions (D-22)
// instead of re-running the check.
func receiptInputs(g *gitstore.Repo, req policy.CheckReq, cand digest.Digest, scriptDigest digest.Digest, inputName string) ([]map[string]any, error) {
	if len(req.Inputs) == 0 {
		return []map[string]any{
			{"name": "candidate", "digest": cand},
			{"name": inputName, "digest": scriptDigest},
		}, nil
	}
	// One input item per declared glob, named by the glob itself: the
	// receipt records what it verified, and the memo key covers each
	// glob's content separately so a base move that leaves a glob's files
	// unchanged reuses memoized executions (D-22).
	inputs := []map[string]any{{"name": inputName, "digest": scriptDigest}}
	for _, glob := range req.Inputs {
		d, err := treePathsDigest(g, cand, []string{glob})
		if err != nil {
			return nil, err
		}
		inputs = append(inputs, map[string]any{"name": glob, "digest": d})
	}
	return inputs, nil
}

// treePathsDigest digests the content of the tree paths the globs match:
// the canonical JSON of {path: blob digest}, keyed by path.
func treePathsDigest(g *gitstore.Repo, tree digest.Digest, globs []string) (digest.Digest, error) {
	files, err := g.FileDigests(tree)
	if err != nil {
		return digest.Digest{}, errs.Internal(err)
	}
	entries := map[string]any{}
	for p, d := range files {
		if policy.MatchAny(globs, p) {
			entries[p] = d.Kind + ":" + d.Value
		}
	}
	if len(entries) == 0 {
		return digest.Digest{}, errs.New("E_POLICY_INVALID", "declared check inputs match no path in the candidate tree", strings.Join(globs, ", "), "FR-402 declares the paths a check consumes; at least one must exist in the claimed change", "fix the policy's require_check inputs globs")
	}
	b, err := canon.Value(entries)
	if err != nil {
		return digest.Digest{}, errs.Internal(err)
	}
	return digest.SHA256(b), nil
}

// shellVerifier runs .jiv/checks/<id>.sh against an exported candidate
// tree and reports one execution. Its identity is verifier:shell/<id>, so
// it can never equal a producer identity by accident (Article IV).
type shellVerifier struct {
	repo    *repo.Repo
	check   string
	timeout time.Duration
}

func (v *shellVerifier) ID() string { return "verifier:shell/" + v.check }

// Kind is the receipt's verifier.kind.
func (v *shellVerifier) Kind() string { return "ci" }

// InputName labels the memo-key input contributed by Version's digest.
func (v *shellVerifier) InputName() string { return "check-script" }

func (v *shellVerifier) script() string {
	return filepath.Join(v.repo.JivDir, "checks", v.check+".sh")
}

// Version is the short digest of the script, so editing the check changes the memo key.
func (v *shellVerifier) Version() (string, digest.Digest) {
	b, err := os.ReadFile(v.script())
	if err != nil {
		d := digest.SHA256([]byte("missing:" + v.check))
		return "missing", d
	}
	d := digest.SHA256(b)
	return d.Value[:12], d
}

// Run executes the check once and returns the execution record.
func (v *shellVerifier) Run(ctx context.Context, tree digest.Digest, claimID string) (map[string]any, error) {
	execID := "exec-" + shortRandom()
	started := v.repo.Now()
	rec := func(state string, output []byte) (map[string]any, error) {
		ex := map[string]any{"exec_id": execID, "started": rfc3339(started), "ended": rfc3339(v.repo.Now()), "state": state, "evidence": []map[string]any{}}
		if len(output) > 0 {
			d, err := v.repo.WriteEvidence(output)
			if err != nil {
				return nil, err
			}
			ex["evidence"] = []map[string]any{{"kind": d.Kind, "value": d.Value, "media_type": "text/plain"}}
		}
		return ex, nil
	}
	if _, err := os.Stat(v.script()); err != nil {
		return rec("missing-evidence", []byte(fmt.Sprintf("no verifier for check %q: expected %s (see .jiv/checks/README.md)\n", v.check, v.script())))
	}
	dir, err := os.MkdirTemp("", "jiv-check-"+v.check+"-*")
	if err != nil {
		return nil, errs.Internal(err)
	}
	defer os.RemoveAll(dir)
	if err := v.repo.Git.ExportTree(tree, dir); err != nil {
		return rec("infrastructure-error", []byte(err.Error()+"\n"))
	}
	cctx, cancel := context.WithTimeout(ctx, v.timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "sh", v.script())
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"JIV_CHECK="+v.check, "JIV_CLAIM="+claimID, "JIV_TREE="+tree.String(), "JIV_REPO="+v.repo.Root, "JIV_EXEC="+execID)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	header := fmt.Sprintf("check=%s exec=%s tree=%s\n---\n", v.check, execID, tree.String())
	output := append([]byte(header), out.Bytes()...)
	switch {
	case cctx.Err() == context.DeadlineExceeded:
		return rec("timeout", append(output, []byte(fmt.Sprintf("---\ntimeout after %s\n", v.timeout))...))
	case err == nil:
		return rec("pass", append(output, []byte("---\nexit 0\n")...))
	default:
		if ee, ok := err.(*exec.ExitError); ok {
			return rec("check-failure", append(output, []byte(fmt.Sprintf("---\nexit %d\n", ee.ExitCode()))...))
		}
		return rec("infrastructure-error", append(output, []byte("---\n"+err.Error()+"\n")...))
	}
}

func shortRandom() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var _ = strings.TrimSpace
