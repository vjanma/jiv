package verbs

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/gitstore"
	"jiv.dev/jiv/internal/graph"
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
	Warnings   []string       `json:"warnings,omitempty"`
	Audit      string         `json:"audit"`
	Chain      []string       `json:"chain,omitempty"`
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
}

// RevocationOut summarizes a revocation.
type RevocationOut struct {
	Revocation string         `json:"revocation"`
	Reason     string         `json:"reason"`
	Via        string         `json:"via"`
	Scope      map[string]any `json:"scope"`
	Created    string         `json:"created"`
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
	out.Record = "chain"
	visited = append(visited, claim.ID)
	cp := claim.Pred()
	producer, _ := cp["producer"].(map[string]any)
	hostInfo, _ := producer["host"].(map[string]any)
	baseMap, _ := cp["base"].(map[string]any)
	cand, _ := claim.SubjectDigest()
	state, _ := r.Graph.ClaimState(ctx, claim.ID)
	paths, _ := r.Graph.PathsOf(ctx, claim.ID)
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
	out.Claim = cs

	adm, err := r.Graph.AdmissionFor(ctx, claim.ID)
	if err != nil {
		return WhyOut{}, err
	}
	if adm != nil {
		visited = append(visited, adm.ID)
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
	intentID := str(cp["intent"].(map[string]any)["id"])
	if intent, err := r.Graph.Get(ctx, intentID); err == nil {
		visited = append(visited, intent.ID)
		ip := intent.Pred()
		ist, _ := r.Graph.IntentState(ctx, intent.ID)
		out.Intent = &IntentSummary{Intent: intent.ID, Goal: str(ip["goal"]), Footprint: strs(ip["footprint"]), External: orEmpty(strs(ip["external"])),
			Principal: str(ip["principal"]), State: ist, Parent: str(ip["parent"]), Created: intent.Created}
	}
	receipts, _ := r.Graph.ReceiptsFor(ctx, claim.ID)
	out.Receipts = []ReceiptOut{}
	for _, rc := range receipts {
		visited = append(visited, rc.ID)
		out.Receipts = append(out.Receipts, receiptOut(r, rc, false))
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
		st, _ := r.Graph.ClaimState(ctx, s.ID)
		visited = append(visited, s.ID)
		out.Siblings = append(out.Siblings, SiblingOut{Claim: s.ID, State: st})
	}
	if len(out.Siblings) == 0 {
		out.SiblingsWy = "no other claim serves this intent"
	}
	out.Chain = visited
	return finishWhy(ctx, r, out, visited)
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
