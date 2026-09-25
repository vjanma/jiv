package verbs

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/identity"
	"jiv.dev/jiv/internal/repo"
)

// WhyIn is the input of jiv why (FR-701..703).
type WhyIn struct {
	Target string `json:"target,omitempty"`
}

// WhyOut is the provenance chain, or {"record": "none"} with the reason.
type WhyOut struct {
	Record     string         `json:"record"`
	Target     string         `json:"target"`
	Why        string         `json:"why,omitempty"`
	Resolved   *ResolvedOut   `json:"resolved,omitempty"`
	Admission  *AdmissionOut  `json:"admission,omitempty"`
	Claim      *ClaimSummary  `json:"claim,omitempty"`
	Intent     *IntentSummary `json:"intent,omitempty"`
	Receipts   []ReceiptOut   `json:"receipts,omitempty"`
	ReceiptsWy string         `json:"receipts_empty_because,omitempty"`
	Siblings   []SiblingOut   `json:"siblings,omitempty"`
	SiblingsWy string         `json:"siblings_empty_because,omitempty"`
	Revocation *RevocationOut `json:"revocation,omitempty"`
	// SignerRevoked displays a revoked signing identity (WS3.3, EC-8):
	// the signature stands (Article V); the token cannot write again.
	SignerRevoked *SignerRevokedOut `json:"signer_revoked,omitempty"`
	Warnings      []string          `json:"warnings,omitempty"`
	Audit         string            `json:"audit"`
	Chain         []string          `json:"chain,omitempty"`
}

// ResolvedOut says how the target was resolved.
type ResolvedOut struct {
	Commit  string `json:"commit,omitempty"`
	Trailer string `json:"trailer,omitempty"`
	Claim   string `json:"claim,omitempty"`
}

// AdmissionOut summarizes an admission.
type AdmissionOut struct {
	Admission string       `json:"admission"`
	Decision  string       `json:"decision"`
	Policy    PolicyRef    `json:"policy"`
	Text      string       `json:"text"`
	Produced  *ProducedOut `json:"produced,omitempty"`
	Mode      string       `json:"mode"`
	Created   string       `json:"created"`
	Reachable *bool        `json:"commit_reachable_from_durable_line,omitempty"`
	// Redacted marks a position the caller may not see (FR-703); it is
	// never set outside the why walk and never renders as a field.
	Redacted bool `json:"-"`
}

// ClaimSummary summarizes a claim.
type ClaimSummary struct {
	Claim        string     `json:"claim"`
	State        string     `json:"state"`
	Producer     string     `json:"producer"`
	Principal    string     `json:"principal"`
	Host         string     `json:"host"`
	Base         TreeRefOut `json:"base"`
	Candidate    TreeRefOut `json:"candidate"`
	ChangedPaths []string   `json:"changed_paths"`
	Coverage     string     `json:"coverage"`
	Rationale    []string   `json:"rationale"`
	Fulfills     bool       `json:"fulfills"`
	Supersedes   string     `json:"supersedes,omitempty"`
	Created      string     `json:"created"`
	// Redacted marks a position the caller may not see (FR-703).
	Redacted bool `json:"-"`
}

// IntentSummary summarizes an intent.
type IntentSummary struct {
	Intent    string   `json:"intent"`
	Goal      string   `json:"goal"`
	Footprint []string `json:"footprint"`
	External  []string `json:"external"`
	Principal string   `json:"principal"`
	State     string   `json:"state"`
	Parent    string   `json:"parent,omitempty"`
	Created   string   `json:"created"`
	// Redacted marks a position the caller may not see (FR-703).
	Redacted bool `json:"-"`
}

// RevocationOut summarizes a revocation.
type RevocationOut struct {
	Revocation string         `json:"revocation"`
	Reason     string         `json:"reason"`
	Via        string         `json:"via"`
	Scope      map[string]any `json:"scope"`
	Created    string         `json:"created"`
	// Redacted marks a position the caller may not see (FR-703).
	Redacted bool `json:"-"`
}

// SignerRevokedOut is the display of a signing identity revoked after it
// signed (WS3.3, EC-8, contract §5). It never rewrites the historical
// records — the signature and any recorded admission stand (Article V) —
// and the note says exactly what the revocation time means for this path.
type SignerRevokedOut struct {
	Principal string `json:"principal"`
	AgentID   string `json:"agent_id"`
	RevokedAt string `json:"revoked_at"`
	Reason    string `json:"reason,omitempty"`
	Record    string `json:"record"`
	Note      string `json:"note"`
}

// displaySignerRevoked consults the ledger-backed revocation list for the
// claim's signing pair and words the display by when the revocation
// happened relative to the records (contract §5, including the
// stale-view anomaly). The read is live — a revocation recorded after
// this query's repo opened still displays. Ledger times are RFC 3339
// UTC, so the string comparison is chronological.
func displaySignerRevoked(ctx context.Context, r *repo.Repo, cs *ClaimSummary, adm *graph.Node) (*SignerRevokedOut, string, bool, error) {
	rec, err := identity.SignerRevocation(ctx, r.Ledger, cs.Principal, cs.Producer)
	if err != nil {
		return nil, "", false, err
	}
	if rec == nil {
		return nil, "", false, nil
	}
	revokedAt := rec.RevokedAt.UTC().Format(time.RFC3339)
	var note string
	switch {
	case adm != nil && adm.Created <= revokedAt:
		note = "signer revoked after admission: the recorded signature and admission stand (Article V); the token cannot write again (E_TOKEN_REVOKED)"
	case cs.Created <= revokedAt:
		note = "signer revoked after the claim was recorded: the recorded signature stands (Article V); the token cannot write again (E_TOKEN_REVOKED)"
	default:
		note = "signer revoked before this claim was recorded: writes after the revocation are refused on a ledger that carries the record (contract §5); this record predates the revocation's presence here"
	}
	return &SignerRevokedOut{
		Principal: cs.Principal,
		AgentID:   cs.Producer,
		RevokedAt: revokedAt,
		Reason:    rec.Reason,
		Record:    rec.Node,
		Note:      note,
	}, rec.Node, true, nil
}

// ---- per-node authorization and redaction (FR-703) ----
//
// Every node the why walk visits is checked against the caller (D-10's
// trust sets: intents are visible to their principal, claims to their
// producer). Nodes the caller may not see render as RedactedStub —
// {id, redacted: true} — while the chain keeps their ids, so the answer's
// shape is preserved without leaking content.

// RedactedStub is what a why position renders as when the caller may not
// see the node: the node's id and nothing else.
type RedactedStub struct {
	ID       string `json:"id"`
	Redacted bool   `json:"redacted"`
}

// nodeVisible reports whether the caller may see node n's content.
func nodeVisible(caller string, n *graph.Node) bool {
	p := n.Pred()
	switch n.Kind {
	case "intent":
		return str(p["principal"]) == caller
	case "claim":
		pr, _ := p["producer"].(map[string]any)
		return str(pr["principal"]) == caller || str(pr["agent_id"]) == caller
	default:
		return false
	}
}

// receiptVisible: a receipt inherits its claim's visibility; a caller may
// additionally see a receipt it issued (the verifier's own attestation,
// D-10's verifier trust set).
func receiptVisible(caller string, claimVisible bool, n *graph.Node) bool {
	if claimVisible {
		return true
	}
	p := n.Pred()
	ver, _ := p["verifier"].(map[string]any)
	return str(ver["id"]) == caller
}

// The five why positions that carry node content implement redaction as a
// marshaling decision, so other verbs (which never set Redacted) are
// unchanged on the wire. The local alias breaks the MarshalJSON recursion.

func (s ClaimSummary) MarshalJSON() ([]byte, error) {
	type alias ClaimSummary
	if s.Redacted {
		return json.Marshal(RedactedStub{ID: s.Claim, Redacted: true})
	}
	return json.Marshal(alias(s))
}

func (s IntentSummary) MarshalJSON() ([]byte, error) {
	type alias IntentSummary
	if s.Redacted {
		return json.Marshal(RedactedStub{ID: s.Intent, Redacted: true})
	}
	return json.Marshal(alias(s))
}

func (s AdmissionOut) MarshalJSON() ([]byte, error) {
	type alias AdmissionOut
	if s.Redacted {
		return json.Marshal(RedactedStub{ID: s.Admission, Redacted: true})
	}
	return json.Marshal(alias(s))
}

func (s ReceiptOut) MarshalJSON() ([]byte, error) {
	type alias ReceiptOut
	if s.Redacted {
		return json.Marshal(RedactedStub{ID: s.Receipt, Redacted: true})
	}
	return json.Marshal(alias(s))
}

func (s SiblingOut) MarshalJSON() ([]byte, error) {
	type alias SiblingOut
	if s.Redacted {
		return json.Marshal(RedactedStub{ID: s.Claim, Redacted: true})
	}
	return json.Marshal(alias(s))
}

func (s RevocationOut) MarshalJSON() ([]byte, error) {
	type alias RevocationOut
	if s.Redacted {
		return json.Marshal(RedactedStub{ID: s.Revocation, Redacted: true})
	}
	return json.Marshal(alias(s))
}

const exWhy = `jiv why src/parser/reader.py:1`

var whyVerb = action.Verb[WhyIn, WhyOut]{
	Name:    "why",
	Summary: "Trace a path:line, commit or claim to its admission, claim, intent, receipts, siblings and any revocation.",
	Example: exWhy,
	Run:     runWhy,
}

var hexRe = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

func runWhy(c *action.Call, in WhyIn) (WhyOut, error) {
	r, ctx, err := env(c)
	if err != nil {
		return WhyOut{}, err
	}
	target := strings.TrimSpace(in.Target)
	if target == "" {
		return WhyOut{}, errs.New("E_SCHEMA", "target is required", "target", "why takes a path:line, a commit, or a claim id (FR-701)", exWhy)
	}
	out := WhyOut{Record: "none", Target: target}
	var claim *graph.Node
	var visited []string

	switch {
	case strings.HasPrefix(target, "sha256:") || (hexRe.MatchString(target) && len(target) == 64):
		claim, err = resolveNode(ctx, r, target, "claim")
		if err != nil {
			return WhyOut{}, err
		}
		out.Resolved = &ResolvedOut{Claim: claim.ID}
	default:
		commitRef := target
		if i := strings.LastIndex(target, ":"); i > 0 && !hexRe.MatchString(target) {
			path, lineText := target[:i], target[i+1:]
			line, err := strconv.Atoi(lineText)
			if err != nil || line < 1 {
				return WhyOut{}, errs.New("E_SCHEMA", "target is not path:line", target, "the line must be a positive integer", exWhy)
			}
			commitRef, err = r.Git.Blame(path, line, r.DurableRef())
			if err != nil {
				return WhyOut{}, err
			}
		}
		commit, err := r.Git.CommitOf(commitRef)
		if err != nil {
			// Not a commit: try a claim id prefix.
			cl, cerr := resolveNode(ctx, r, target, "claim")
			if cerr != nil {
				return WhyOut{}, errs.New("E_NOT_FOUND", "target is neither a path:line at "+r.DurableRef()+", a commit, nor a claim id", target,
					"", exWhy)
			}
			claim = cl
			out.Resolved = &ResolvedOut{Claim: cl.ID}
			break
		}
		msg, err := r.Git.CommitMessage(commit.Value)
		if err != nil {
			return WhyOut{}, err
		}
		trailer := gitstore.Trailer(msg, "Jiv-Claim")
		out.Resolved = &ResolvedOut{Commit: commit.Value, Trailer: trailer}
		if trailer == "" {
			out.Why = fmt.Sprintf("commit %s carries no Jiv-Claim trailer; jiv does not infer provenance from commit metadata (FR-702)", commit.Value[:12])
			return finishWhy(ctx, r, out, visited)
		}
		cl, err := r.Graph.Get(ctx, trailer)
		if err != nil {
			out.Why = fmt.Sprintf("commit %s names claim %s but this ledger has no such node; the claim may live in another ledger", commit.Value[:12], trailer)
			return finishWhy(ctx, r, out, visited)
		}
		claim = cl
		out.Resolved.Claim = cl.ID
	}

	// Walk: admission -> claim -> intent; claim -> receipts; siblings; revocation.
	// Every visited node is authorization-checked against the caller (FR-703);
	// nodes the caller may not see render as {id, redacted: true} with the
	// chain's shape preserved.
	out.Record = "chain"
	visited = append(visited, claim.ID)
	cp := claim.Pred()
	claimVisible := nodeVisible(r.Principal(), claim)
	producer, _ := cp["producer"].(map[string]any)
	hostInfo, _ := producer["host"].(map[string]any)
	baseMap, _ := cp["base"].(map[string]any)
	cand, _ := claim.SubjectDigest()
	state, _ := r.Graph.ClaimState(ctx, claim.ID)
	paths, _ := r.Graph.PathsOf(ctx, claim.ID)
	durableTree, hasDurable, derr := r.DurableTree(ctx)
	hasDurable = hasDurable && derr == nil
	// FR-504: a recorded or routed claim whose base is not the durable
	// line's tree is stale — the evidence was made against a base that no
	// longer exists. Superseded, lost, and revoked states are the ledger's
	// own; admit's rebase resolves staleness by supersession.
	if state == "recorded" || state == "routed" {
		if bt := digestFrom(baseMap["tree"]); !bt.IsZero() {
			if hasDurable && durableTree != bt {
				state = "stale"
			}
		}
	}
	// FR-507: a lost state is explained from the record — the admission
	// that displaced this claim recorded the reason.
	if state == "lost" {
		if reason, admID, ok := recordedLoss(ctx, r, claim.ID); ok {
			out.Warnings = append(out.Warnings, "this claim is lost: "+reason+" (recorded by admission "+short(admID)+")")
		}
	}
	var rationale []string
	if rs, ok := cp["rationale"].([]any); ok {
		for _, x := range rs {
			if m, ok := x.(map[string]any); ok {
				b, _ := m["blob"].(map[string]any)
				rationale = append(rationale, str(m["source"])+" "+str(b["kind"])+":"+str(b["value"]))
			}
		}
	}
	attemptInfo, _ := cp["attempt"].(map[string]any)
	cs := &ClaimSummary{Claim: claim.ID, State: state, Producer: str(producer["agent_id"]), Principal: str(producer["principal"]),
		Host: str(hostInfo["kind"]) + ":" + str(hostInfo["locator"]), Base: TreeRefOut{Tree: digestFrom(baseMap["tree"])},
		Candidate: TreeRefOut{Tree: cand}, ChangedPaths: orEmpty(paths), Coverage: str(attemptInfo["coverage"]),
		Rationale: orEmpty(rationale), Fulfills: cp["fulfills"] == true, Supersedes: str(cp["supersedes"]), Created: claim.Created}
	if bc := digestFrom(baseMap["commit"]); !bc.IsZero() {
		cs.Base.Commit = &bc
	}
	cs.Redacted = !claimVisible
	out.Claim = cs

	adm, err := r.Graph.AdmissionFor(ctx, claim.ID)
	if err != nil {
		return WhyOut{}, err
	}
	if adm != nil {
		visited = append(visited, adm.ID)
		if !claimVisible {
			// The admission inherits the claim's visibility (FR-703): a
			// redacted position carries no reachability or decision text.
			out.Admission = &AdmissionOut{Admission: adm.ID, Redacted: true}
			if rev, _ := r.Graph.RevocationFor(ctx, adm.ID); rev != nil {
				visited = append(visited, rev.ID)
				out.Revocation = &RevocationOut{Revocation: rev.ID, Redacted: true}
			}
		} else {
			ap := adm.Pred()
			polm, _ := ap["policy"].(map[string]any)
			version := 0
			if f, ok := polm["version"].(float64); ok {
				version = int(f)
			}
			pr := PolicyRef{Name: str(polm["name"]), Version: version, Tier: str(polm["tier"])}
			ao := &AdmissionOut{Admission: adm.ID, Decision: str(ap["decision"]), Policy: pr, Mode: str(ap["mode"]), Created: adm.Created,
				Text: fmt.Sprintf("admitted under policy %s (tier %s)", pr.String(), pr.Tier)}
			if pm, ok := ap["produced"].(map[string]any); ok {
				ao.Produced = &ProducedOut{Commit: digestFrom(pm["commit"]), Ref: str(pm["ref"]), Mover: str(pm["mover"])}
				reachable := r.Git.IsAncestor(ao.Produced.Commit.Value, r.DurableRef())
				ao.Reachable = &reachable
				if !reachable {
					out.Warnings = append(out.Warnings, "admission commit "+ao.Produced.Commit.Value[:12]+" is not reachable from the durable line "+r.DurableRef()+" (force-push or rewrite after admission); the ledger record stands")
				}
			}
			out.Admission = ao
			if rev, _ := r.Graph.RevocationFor(ctx, adm.ID); rev != nil {
				visited = append(visited, rev.ID)
				rp := rev.Pred()
				scope, _ := rp["scope"].(map[string]any)
				out.Revocation = &RevocationOut{Revocation: rev.ID, Reason: str(rp["reason"]), Via: str(rp["via"]), Scope: scope, Created: rev.Created}
			}
		}
	}
	// A revoked signing identity is display, not deletion (WS3.3, EC-8):
	// the signature and any recorded admission stand untouched (Article
	// V) while the revocation rides the walked chain (FR-701). Redacted
	// positions say nothing about the signer (FR-703).
	if claimVisible {
		sr, recNode, revoked, err := displaySignerRevoked(ctx, r, cs, adm)
		if err != nil {
			return WhyOut{}, err
		}
		if revoked {
			visited = append(visited, recNode)
			out.SignerRevoked = sr
			out.Warnings = append(out.Warnings, "signer revoked after signing ("+cs.Principal+" / "+cs.Producer+" at "+sr.RevokedAt+"); the recorded signature and any admission stand (Article V)")
		}
	}
	im, _ := cp["intent"].(map[string]any)
	intentID := str(im["id"])
	if intent, err := r.Graph.Get(ctx, intentID); err == nil {
		visited = append(visited, intent.ID)
		ip := intent.Pred()
		ist, _ := r.Graph.IntentState(ctx, intent.ID)
		is := &IntentSummary{Intent: intent.ID, Goal: str(ip["goal"]), Footprint: strs(ip["footprint"]), External: orEmpty(strs(ip["external"])),
			Principal: str(ip["principal"]), State: ist, Parent: str(ip["parent"]), Created: intent.Created}
		is.Redacted = !nodeVisible(r.Principal(), intent)
		out.Intent = is
	}
	receipts, _ := r.Graph.ReceiptsFor(ctx, claim.ID)
	out.Receipts = []ReceiptOut{}
	for _, rc := range receipts {
		visited = append(visited, rc.ID)
		ro := receiptOut(r, rc, false)
		ro.Redacted = !receiptVisible(r.Principal(), claimVisible, rc)
		out.Receipts = append(out.Receipts, ro)
	}
	if len(out.Receipts) == 0 {
		out.ReceiptsWy = "no receipt attests this claim; run jiv verify " + short(claim.ID)
	}
	out.Siblings = []SiblingOut{}
	sibs, _ := r.Graph.ClaimsFor(ctx, intentID)
	for _, s := range sibs {
		if s.ID == claim.ID {
			continue
		}
		visited = append(visited, s.ID)
		if nodeVisible(r.Principal(), s) {
			st, _ := r.Graph.ClaimState(ctx, s.ID)
			// FR-504: a sibling on a moved base is stale, like the main
			// claim's own overlay.
			if st == "recorded" || st == "routed" {
				sp := s.Pred()
				bm, _ := sp["base"].(map[string]any)
				if bt := digestFrom(bm["tree"]); !bt.IsZero() && hasDurable && durableTree != bt {
					st = "stale"
					out.Warnings = append(out.Warnings, "sibling claim "+short(s.ID)+" is stale: its base tree is not the durable line's tree (FR-504)")
				}
			}
			// FR-507: a lost sibling is explained from the record.
			if st == "lost" {
				if reason, admID, ok := recordedLoss(ctx, r, s.ID); ok {
					out.Warnings = append(out.Warnings, "sibling claim "+short(s.ID)+" is lost: "+reason+" (recorded by admission "+short(admID)+")")
				}
			}
			out.Siblings = append(out.Siblings, SiblingOut{Claim: s.ID, State: st})
		} else {
			out.Siblings = append(out.Siblings, SiblingOut{Claim: s.ID, Redacted: true})
		}
	}
	if len(out.Siblings) == 0 {
		out.SiblingsWy = "no other claim serves this intent"
	}
	out.Chain = visited
	return finishWhy(ctx, r, out, visited)
}

// recordedLoss finds the recorded loss of claim claimID (FR-507): the
// admission whose predicate lists it as lost, with its reason. Ledgers
// written before the reason was recorded derive the state without a
// record; the boolean reports whether the record exists.
func recordedLoss(ctx context.Context, r *repo.Repo, claimID string) (reason, admID string, ok bool) {
	n, err := r.Graph.Get(ctx, claimID)
	if err != nil || n == nil {
		return "", "", false
	}
	im, _ := n.Pred()["intent"].(map[string]any)
	sibs, err := r.Graph.ClaimsFor(ctx, str(im["id"]))
	if err != nil {
		return "", "", false
	}
	for _, s := range sibs {
		adm, err := r.Graph.AdmissionFor(ctx, s.ID)
		if err != nil || adm == nil {
			continue
		}
		entries, _ := adm.Pred()["lost"].([]any)
		for _, e := range entries {
			if em, ok := e.(map[string]any); ok && str(em["claim"]) == claimID {
				return str(em["reason"]), adm.ID, true
			}
		}
	}
	return "", "", false
}

// finishWhy writes the audit entry (FR-703) and returns the result.
func finishWhy(ctx context.Context, r *repo.Repo, out WhyOut, visited []string) (WhyOut, error) {
	if visited == nil {
		visited = []string{}
	}
	b, _ := json.Marshal(out)
	signer, err := r.Signer(r.Principal())
	if err != nil {
		return WhyOut{}, err
	}
	n, err := r.Graph.Write(ctx, signer, "audit", []map[string]any{graph.SubjectOf("target", digest.SHA256([]byte(out.Target)))}, map[string]any{
		"caller": r.Principal(), "target": out.Target, "nodes": visited, "at": r.NowString(), "result": digest.SHA256(b),
	})
	if err != nil {
		return WhyOut{}, err
	}
	out.Audit = n.ID
	return out, nil
}
