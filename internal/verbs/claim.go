package verbs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/host"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/repo"
)

// ClaimIn is the input of jiv claim (FR-301, FR-303..306, FR-104).
type ClaimIn struct {
	Attempt       string `json:"attempt,omitempty"`
	Rationale     string `json:"rationale,omitempty"`
	RationaleFile string `json:"rationale_file,omitempty"`
	Fulfills      bool   `json:"fulfills,omitempty"`
	Stamp         bool   `json:"stamp,omitempty"`
}

// ClaimOut is the output of jiv claim.
type ClaimOut struct {
	Claim        string         `json:"claim"`
	Intent       string         `json:"intent"`
	Attempt      string         `json:"attempt"`
	Producer     string         `json:"producer"`
	Base         TreeRefOut     `json:"base"`
	Candidate    TreeRefOut     `json:"candidate"`
	ChangedPaths []string       `json:"changed_paths"`
	Lines        int            `json:"lines_changed"`
	Coverage     string         `json:"coverage"`
	Authorship   string         `json:"authorship"`
	Siblings     []string       `json:"siblings"`
	SiblingsWhy  string         `json:"siblings_empty_because,omitempty"`
	Supersedes   string         `json:"supersedes,omitempty"`
	TreeRef      string         `json:"tree_ref"`
	Expires      string         `json:"expires"`
	Rationale    []string       `json:"rationale"`
	RationaleWhy string         `json:"rationale_empty_because,omitempty"`
	Stamped      *digest.Digest `json:"commit,omitempty"`
	Trailer      string         `json:"trailer,omitempty"`
	State        string         `json:"state"`
	Fulfills     bool           `json:"fulfills"`
	Created      string         `json:"created"`
	Swept        []string       `json:"swept_expired_refs"`
}

const exClaim = `jiv claim --attempt <attempt-id> --stamp`

var claimVerb = action.Verb[ClaimIn, ClaimOut]{
	Name:    "claim",
	Summary: "Turn an adopted attempt's current tree into a signed claim-v0; optionally stamp a commit with the Jiv-Claim trailer.",
	Example: exClaim,
	Run:     runClaim,
}

func runClaim(c *action.Call, in ClaimIn) (ClaimOut, error) {
	r, ctx, err := env(c)
	if err != nil {
		return ClaimOut{}, err
	}
	attempt, err := resolveNode(ctx, r, in.Attempt, "attempt")
	if err != nil {
		if in.Attempt == "" {
			return ClaimOut{}, errs.New("E_SCHEMA", "attempt is required", "attempt", "a claim is made from an adopted attempt (FR-301)", exClaim)
		}
		return ClaimOut{}, err
	}
	if st, _ := r.Graph.AttemptState(ctx, attempt.ID); st == "released" {
		return ClaimOut{}, errs.New("E_HOST_UNREACHABLE", "attempt was released", attempt.ID, "a released attempt's workspace is gone (state machines)", "jiv adopt again")
	}
	ap := attempt.Pred()
	intentID := str(ap["intent"])
	intent, err := r.Graph.Get(ctx, intentID)
	if err != nil {
		return ClaimOut{}, err
	}
	if st, _ := r.Graph.IntentState(ctx, intentID); st != "open" {
		return ClaimOut{}, errs.New("E_INTENT_CLOSED", "intent is not open", intentID+" is "+st,
			"a closed or fulfilled intent accepts no new claims (FR-105)", "jiv intend \"<goal>\" --footprint <glob>")
	}
	prod, _ := ap["producer"].(map[string]any)
	hostInfo, _ := prod["host"].(map[string]any)
	adapter, err := host.Get(str(hostInfo["kind"]))
	if err != nil {
		return ClaimOut{}, err
	}
	h, err := adapter.Attach(ctx, r.Git, str(hostInfo["locator"]), r.DurableRef())
	if err != nil {
		return ClaimOut{}, err
	}
	baseMap, _ := ap["base"].(map[string]any)
	base := digestFrom(baseMap["tree"])
	candidate, err := adapter.Snapshot(h)
	if err != nil {
		return ClaimOut{}, err
	}
	if candidate == base {
		return ClaimOut{}, errs.New("E_EMPTY_CLAIM", "candidate tree equals the attempt's base tree", candidate.String(),
			"nothing changed in "+str(hostInfo["locator"])+" since adopt (FR-305)", "edit files in the workspace, then jiv claim --attempt "+short(attempt.ID))
	}
	pol, err := r.Policy()
	if err != nil {
		return ClaimOut{}, err
	}
	changed, err := r.Git.ChangedPaths(base, candidate)
	if err != nil {
		return ClaimOut{}, err
	}
	hunks, err := r.Git.Hunks(base, candidate)
	if err != nil {
		return ClaimOut{}, err
	}
	lines := 0
	for _, hk := range hunks {
		lines += hk.Added + hk.Removed
	}
	// Rule 10: denied paths.
	for _, p := range changed {
		if pol.Denied(p, roles(r.Principal())) {
			return ClaimOut{}, errs.New("E_DENY_PATH", "claim touches a path policy denies", p,
				fmt.Sprintf("policy %s denies %s unless the principal carries role %s (rule 10)", pol.Ref(), strings.Join(pol.Deny.Paths, ", "), orNone(pol.Deny.UnlessRole)),
				"revert the change to "+p+" in the workspace and claim again")
		}
	}
	// Rule 7: lease-protected paths need a lease held by this intent (FR-104).
	for _, p := range changed {
		if _, protected := pol.LeaseProtected(p); !protected {
			continue
		}
		cur, err := r.Graph.ActiveLease(ctx, p)
		if err != nil {
			return ClaimOut{}, err
		}
		if cur == nil {
			return ClaimOut{}, errs.New("E_LEASE_HELD", "lease-protected path changed without a lease", p,
				"policy "+pol.Ref()+" declares this path class lease-protected and this intent holds no lease on it (FR-104)",
				"jiv intend --renew "+short(intentID)+" after granting: jiv intend ... --lease "+p).
				With(map[string]any{"holder": nil, "expires": nil, "path": p})
		}
		if str(cur.Pred()["holder"]) != intentID {
			return ClaimOut{}, errs.New("E_LEASE_HELD", "lease-protected path is leased by another intent",
				fmt.Sprintf("%s held by %s until %s", p, str(cur.Pred()["holder"]), str(cur.Pred()["expires"])),
				"at most one intent holds a path's lease (FR-103, FR-104)", "wait for expiry or ask a security owner to break it").
				With(map[string]any{"holder": str(cur.Pred()["holder"]), "expires": str(cur.Pred()["expires"]), "path": p})
		}
	}
	// Coverage and authorship from the adapter's evidence (FR-204, FR-304,
	// Article XII): a hunk is agent-authored only when an event links its
	// file's exact candidate content; hunks inside a capture gap stay
	// unknown rather than guessed.
	events, err := adapter.Events(h)
	if err != nil {
		return ClaimOut{}, err
	}
	gaps, err := host.GapsOf(adapter, h)
	if err != nil {
		return ClaimOut{}, err
	}
	digests, err := r.Git.FileDigests(candidate)
	if err != nil {
		return ClaimOut{}, err
	}
	coverage, covered := host.ClassifyCoverage(events, gaps, changed, digests)
	authorship := authorshipFromHunks(hunks, changed, func(p string) string {
		if covered[p] {
			return "agent"
		}
		return "unknown"
	})
	coveredCount := 0
	for _, p := range changed {
		if covered[p] {
			coveredCount++
		}
	}
	authorshipOut := "unknown"
	switch {
	case coveredCount == len(changed) && len(changed) > 0:
		authorshipOut = "agent"
	case coveredCount > 0:
		authorshipOut = "mixed"
	}
	// Trace capture (C-4, by default): the allowlisted event stream is
	// persisted as an evidence blob — the projected shape only. The blob is
	// content-addressed in the evidence store; surfacing it on a frozen
	// surface (claim statement or OpenAPI output) needs a contracts
	// revision, so it is recorded, not yet referenced (QUESTIONS.md O4).
	if len(events) > 0 {
		raw, err := json.Marshal(events)
		if err != nil {
			return ClaimOut{}, errs.Internal(err)
		}
		if _, err := r.WriteEvidence(raw); err != nil {
			return ClaimOut{}, err
		}
	}
	// Rationale (C-4): producer-supplied text as a blob; adapter-extracted when a host supplies it.
	rationale := []map[string]any{}
	var rationaleDigests []string
	text := in.Rationale
	if in.RationaleFile != "" {
		b, err := os.ReadFile(in.RationaleFile)
		if err != nil {
			return ClaimOut{}, errs.New("E_SCHEMA", "cannot read rationale file", in.RationaleFile, err.Error(), "")
		}
		text = string(b)
	}
	if strings.TrimSpace(text) != "" {
		d, err := r.WriteEvidence([]byte(text))
		if err != nil {
			return ClaimOut{}, err
		}
		rationale = append(rationale, map[string]any{"kind": "assertion", "source": "producer-supplied", "blob": d})
		rationaleDigests = append(rationaleDigests, d.String())
	}
	// C-4's second source, labelled: the host's final assistant message,
	// extracted by the adapter — the first host that can supply one.
	if re, ok := adapter.(host.RationaleExtractor); ok {
		if extracted, ok := re.RationaleText(h); ok && strings.TrimSpace(extracted) != "" {
			d, err := r.WriteEvidence([]byte(extracted))
			if err != nil {
				return ClaimOut{}, err
			}
			rationale = append(rationale, map[string]any{"kind": "assertion", "source": "adapter-extracted", "blob": d})
			rationaleDigests = append(rationaleDigests, d.String())
		}
	}
	// Siblings: claims for the same intent from other attempts; supersedes: the latest claim from this attempt.
	siblings := []string{}
	supersedes := ""
	all, err := r.Graph.ClaimsFor(ctx, intentID)
	if err != nil {
		return ClaimOut{}, err
	}
	for _, cl := range all {
		cp, _ := cl.Pred()["attempt"].(map[string]any)
		if str(cp["id"]) == attempt.ID {
			supersedes = cl.ID // write order, so the last one wins
			continue
		}
		siblings = append(siblings, cl.ID)
	}
	ip := intent.Pred()
	pred := map[string]any{
		"intent": map[string]any{
			"id": intentID, "goal_digest": digest.SHA256([]byte(str(ip["goal"]))),
			"footprint": strs(ip["footprint"]), "external": orEmpty(strs(ip["external"])),
		},
		"base":       baseMap,
		"producer":   prod,
		"attempt":    attemptPred(attempt.ID, coverage, gaps),
		"authorship": authorship,
		"rationale":  rationale,
		"siblings":   siblings,
		"fulfills":   in.Fulfills,
		"created":    r.NowString(),
	}
	if supersedes != "" {
		pred["supersedes"] = supersedes
	}
	signer, err := r.Signer(str(prod["agent_id"]))
	if err != nil {
		return ClaimOut{}, err
	}
	n, err := r.Graph.Write(ctx, signer, "claim", []map[string]any{graph.SubjectOf("candidate", candidate)}, pred)
	if err != nil {
		return ClaimOut{}, err
	}
	// TTL sweeper (FR-303): drop claim refs whose trees have expired; the
	// ledger decides expiry from each claim's created time and the policy TTL (D-28).
	swept, _ := r.Git.Sweep(func(id string) bool { return claimExpired(ctx, r, pol, id) })
	ref, err := r.Git.WriteClaimRef(n.ID, candidate)
	if err != nil {
		return ClaimOut{}, err
	}
	expires := rfc3339(r.Now().Add(pol.ClaimTreeTTL()))
	out := ClaimOut{
		Claim: n.ID, Intent: intentID, Attempt: attempt.ID, Producer: str(prod["agent_id"]),
		Base: TreeRefOut{Tree: base}, Candidate: TreeRefOut{Tree: candidate},
		ChangedPaths: changed, Lines: lines, Coverage: coverage, Authorship: authorshipOut + " (" + coverage + ")",
		Siblings: siblings, Supersedes: supersedes, TreeRef: ref, Expires: expires,
		Rationale: orEmpty(rationaleDigests), State: "recorded", Fulfills: in.Fulfills, Created: n.Created,
		Swept: orEmpty(swept),
	}
	if c := digestFrom(baseMap["commit"]); !c.IsZero() {
		out.Base.Commit = &c
	}
	if len(siblings) == 0 {
		out.SiblingsWhy = "no other attempt has claimed against this intent"
	}
	if len(rationaleDigests) == 0 {
		out.RationaleWhy = "no --rationale given and the git-worktree host supplies no final message (C-4)"
	}
	if in.Stamp {
		msg := fmt.Sprintf("%s\n\nJiv-Claim: %s\n", firstLine(str(ip["goal"])), n.ID)
		commit, err := h.Worktree().CommitTree(candidate, msg)
		if err != nil {
			return ClaimOut{}, err
		}
		out.Stamped = &commit
		out.Candidate.Commit = &commit
		out.Trailer = "Jiv-Claim: " + n.ID
	}
	return out, nil
}

// claimExpired reports whether a claim's tree ref is past its TTL. Unknown
// ids (refs left by another ledger) are never swept.
func claimExpired(ctx context.Context, r *repo.Repo, pol *policy.Policy, id string) bool {
	n, err := r.Graph.Get(ctx, id)
	if err != nil || n.Kind != "claim" {
		return false
	}
	created, err := time.Parse(time.RFC3339Nano, n.Created)
	if err != nil {
		return false
	}
	return !r.Now().Before(created.Add(pol.ClaimTreeTTL()))
}

// authorshipFromHunks assigns per-hunk classes via classOf(path): agent
// when an event links the path's exact content, unknown otherwise (FR-304).
// attemptPred is the claim predicate's attempt field: the attempt id, the
// claim-time coverage class, and the capture-gap intervals when the session
// lost hooks mid-attempt (FR-304 edge case). Gap intervals live on the
// persisted node — the frozen OpenAPI keeps ClaimOut to its recorded shape.
func attemptPred(id, coverage string, gaps [][2]string) map[string]any {
	p := map[string]any{"id": id, "coverage": coverage}
	if len(gaps) > 0 {
		p["gaps"] = gaps
	}
	return p
}

func authorshipFromHunks(hunks []gitHunk, changed []string, classOf func(string) string) []map[string]any {
	byPath := map[string][]map[string]any{}
	order := []string{}
	for _, hk := range hunks {
		if hk.Path == "" {
			continue
		}
		if _, ok := byPath[hk.Path]; !ok {
			order = append(order, hk.Path)
		}
		byPath[hk.Path] = append(byPath[hk.Path], map[string]any{"range": []int{hk.Start, maxInt(hk.End, hk.Start)}, "class": classOf(hk.Path)})
	}
	for _, p := range changed {
		if _, ok := byPath[p]; !ok {
			order = append(order, p)
			byPath[p] = []map[string]any{}
		}
	}
	out := []map[string]any{}
	for _, p := range order {
		out = append(out, map[string]any{"path": p, "hunks": byPath[p]})
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 72 {
		s = s[:72]
	}
	if s == "" {
		s = "jiv claim"
	}
	return s
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func digestFrom(v any) digest.Digest {
	m, _ := v.(map[string]any)
	return digest.Digest{Kind: str(m["kind"]), Value: str(m["value"])}
}

// classifyClaim classifies a recorded claim for verify and admit.
func classifyClaim(r interface {
	ChangedPaths(a, b digest.Digest) ([]string, error)
	Hunks(a, b digest.Digest) ([]gitHunk, error)
}, pol *policy.Policy, cl *graph.Node) (*policy.Tier, []string, int, error) {
	p := cl.Pred()
	baseMap, _ := p["base"].(map[string]any)
	base := digestFrom(baseMap["tree"])
	cand, err := cl.SubjectDigest()
	if err != nil {
		return nil, nil, 0, errs.Internal(err)
	}
	var paths []string
	if auth, ok := p["authorship"].([]any); ok {
		for _, a := range auth {
			if m, ok := a.(map[string]any); ok {
				paths = append(paths, str(m["path"]))
			}
		}
	}
	lines := 0
	if hunks, err := r.Hunks(base, cand); err == nil {
		for _, hk := range hunks {
			lines += hk.Added + hk.Removed
		}
	}
	return pol.Classify(policy.Change{Paths: paths, Lines: lines}), paths, lines, nil
}
