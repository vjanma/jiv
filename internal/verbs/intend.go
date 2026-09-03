package verbs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/graph"
	"jiv.dev/jiv/internal/policy"
	"jiv.dev/jiv/internal/repo"
)

// IntendIn is the input of jiv intend (FR-101, FR-102, FR-103, FR-106).
type IntendIn struct {
	Goal        string         `json:"goal,omitempty"`
	Footprint   []string       `json:"footprint,omitempty"`
	External    []string       `json:"external,omitempty"`
	Parent      string         `json:"parent,omitempty"`
	Constraints map[string]any `json:"constraints,omitempty"`
	// Lease lists paths to lease for the new intent (policy rule 7).
	Lease []string `json:"lease,omitempty"`
	// Renew, Release and Break act on an existing intent's leases instead of registering (D-26).
	Renew   string `json:"renew,omitempty"`
	Release string `json:"release,omitempty"`
	Break   string `json:"break,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// IntendOut is the output of jiv intend.
type IntendOut struct {
	Intent    string         `json:"intent"`
	Goal      string         `json:"goal"`
	Footprint []string       `json:"footprint"`
	External  []string       `json:"external"`
	Parent    string         `json:"parent,omitempty"`
	Principal string         `json:"principal"`
	State     string         `json:"state"`
	Created   string         `json:"created"`
	Advice    Advice         `json:"advice"`
	Leases    []LeaseOut     `json:"leases"`
	Extra     map[string]any `json:"lease_action,omitempty"`
}

// Advice is what the registry answers (FR-102).
type Advice struct {
	Overlapping          []OverlapOut `json:"overlapping"`
	OverlappingEmpty     string       `json:"overlapping_empty_because,omitempty"`
	History              []HistoryOut `json:"history"`
	HistoryEmpty         string       `json:"history_empty_because,omitempty"`
	Tier                 string       `json:"tier"`
	Policy               PolicyRef    `json:"policy"`
	Leases               []LeaseNeed  `json:"leases"`
	LeasesEmpty          string       `json:"leases_empty_because,omitempty"`
	ParentAdviceIncluded bool         `json:"parent_advice_included,omitempty"`
}

// OverlapOut is an open intent whose footprint overlaps.
type OverlapOut struct {
	Intent    string   `json:"intent"`
	Goal      string   `json:"goal"`
	Footprint []string `json:"footprint"`
	Principal string   `json:"principal"`
	Producers []string `json:"producers"`
	Hosts     []string `json:"hosts"`
	Age       string   `json:"age"`
	Via       string   `json:"via,omitempty"`
}

// HistoryOut is a lost or revoked claim on overlapping paths.
type HistoryOut struct {
	Claim  string   `json:"claim"`
	State  string   `json:"state"`
	Reason string   `json:"reason"`
	Paths  []string `json:"paths"`
	Age    string   `json:"age"`
}

// LeaseNeed says a footprint path class needs a lease and who holds it.
type LeaseNeed struct {
	PathClass string `json:"path_class"`
	Path      string `json:"path,omitempty"`
	Holder    string `json:"holder,omitempty"`
	Expires   string `json:"expires,omitempty"`
	TTL       string `json:"ttl"`
}

// LeaseOut is a lease this intent holds.
type LeaseOut struct {
	Lease     string `json:"lease"`
	Path      string `json:"path"`
	PathClass string `json:"path_class"`
	Expires   string `json:"expires"`
	State     string `json:"state"`
}

const exIntend = `jiv intend "make CSV parser streaming" --footprint "src/parser/**"`

var intendVerb = action.Verb[IntendIn, IntendOut]{
	Name:    "intend",
	Summary: "Register a goal and footprint; receive advice on overlaps, history, tier and leases. Also renews, releases or breaks leases.",
	Example: exIntend,
	Run:     runIntend,
}

func runIntend(c *action.Call, in IntendIn) (IntendOut, error) {
	r, ctx, err := env(c)
	if err != nil {
		return IntendOut{}, err
	}
	pol, err := r.Policy()
	if err != nil {
		return IntendOut{}, err
	}
	if in.Renew != "" || in.Release != "" || in.Break != "" {
		return leaseAction(ctx, r, pol, in)
	}
	if strings.TrimSpace(in.Goal) == "" {
		return IntendOut{}, errs.New("E_SCHEMA", "goal is required", "goal", "an intent is a goal plus a footprint (FR-101)", exIntend)
	}
	if len(in.Footprint) == 0 {
		return IntendOut{}, errs.New("E_FOOTPRINT_EMPTY", "footprint is required", "footprint: []",
			"the registry answers who else is in these paths and which tier they face; it cannot without a footprint (FR-102)",
			exIntend)
	}
	if len(in.Goal) > 2000 {
		return IntendOut{}, errs.New("E_SCHEMA", "goal exceeds 2000 characters", fmt.Sprint(len(in.Goal)), "FR-101", "")
	}
	var parent *graph.Node
	if in.Parent != "" {
		parent, err = resolveNode(ctx, r, in.Parent, "intent")
		if err != nil {
			return IntendOut{}, err
		}
		if st, _ := r.Graph.IntentState(ctx, parent.ID); st != "open" {
			return IntendOut{}, errs.New("E_PARENT_CLOSED", "parent intent is not open", parent.ID+" is "+st,
				"a child intent serves an open parent (FR-106)", "omit --parent, or pick an open intent")
		}
	}
	external := in.External
	if external == nil {
		external = []string{}
	}
	pred := map[string]any{
		"goal": in.Goal, "footprint": in.Footprint, "external": external,
		"principal": r.Principal(), "created": r.NowString(),
	}
	if in.Constraints != nil {
		pred["constraints"] = in.Constraints
	}
	if parent != nil {
		pred["parent"] = parent.ID
	}
	signer, err := r.Signer(r.Principal())
	if err != nil {
		return IntendOut{}, err
	}
	n, err := r.Graph.Write(ctx, signer, "intent", []map[string]any{graph.SubjectOf("goal", digest.SHA256([]byte(in.Goal)))}, pred)
	if err != nil {
		return IntendOut{}, err
	}
	out := IntendOut{Intent: n.ID, Goal: in.Goal, Footprint: in.Footprint, External: external, Principal: r.Principal(), State: "open", Created: n.Created, Leases: []LeaseOut{}}
	if parent != nil {
		out.Parent = parent.ID
	}
	out.Advice, err = advise(ctx, r, pol, n, in.Footprint, parent)
	if err != nil {
		return IntendOut{}, err
	}
	for _, path := range in.Lease {
		l, err := grantLease(ctx, r, pol, n.ID, path, "")
		if err != nil {
			return IntendOut{}, err
		}
		out.Leases = append(out.Leases, l)
	}
	return out, nil
}

// advise computes FR-102 advice for a footprint, including the parent's (FR-106).
func advise(ctx context.Context, r *repo.Repo, pol *policy.Policy, self *graph.Node, footprint []string, parent *graph.Node) (Advice, error) {
	adv := Advice{Overlapping: []OverlapOut{}, History: []HistoryOut{}, Leases: []LeaseNeed{}}
	now := r.Now()
	selfID := ""
	if self != nil {
		selfID = self.ID
	}
	open, err := r.Graph.OpenIntents(ctx)
	if err != nil {
		return adv, err
	}
	seen := map[string]bool{}
	addOverlaps := func(fp []string, via string) error {
		for _, o := range open {
			if o.ID == selfID || seen[o.ID] || (parent != nil && o.ID == parent.ID) {
				continue
			}
			ofp := strs(o.Pred()["footprint"])
			if !policy.Overlap(fp, ofp) {
				continue
			}
			seen[o.ID] = true
			ov := OverlapOut{Intent: o.ID, Goal: str(o.Pred()["goal"]), Footprint: ofp, Principal: str(o.Pred()["principal"]), Age: age(o.Created, now), Via: via, Producers: []string{}, Hosts: []string{}}
			atts, _ := r.Graph.AttemptsFor(ctx, o.ID)
			for _, a := range atts {
				prod, _ := a.Pred()["producer"].(map[string]any)
				ov.Producers = appendUnique(ov.Producers, str(prod["agent_id"]))
				host, _ := prod["host"].(map[string]any)
				ov.Hosts = appendUnique(ov.Hosts, str(host["kind"])+":"+str(host["locator"]))
			}
			adv.Overlapping = append(adv.Overlapping, ov)
		}
		return nil
	}
	if err := addOverlaps(footprint, ""); err != nil {
		return adv, err
	}
	if parent != nil {
		if err := addOverlaps(strs(parent.Pred()["footprint"]), "parent "+short(parent.ID)); err != nil {
			return adv, err
		}
		adv.ParentAdviceIncluded = true
	}
	if len(adv.Overlapping) == 0 {
		adv.OverlappingEmpty = "no other open intent has a footprint overlapping " + strings.Join(footprint, ", ")
	}
	// History: lost or revoked claims on overlapping paths within the lookback.
	lookback := now.Add(-pol.AdviceLookback())
	claims, err := r.Graph.AllClaims(ctx)
	if err != nil {
		return adv, err
	}
	for _, cl := range claims {
		created, err := time.Parse(time.RFC3339Nano, cl.Created)
		if err == nil && created.Before(lookback) {
			continue
		}
		paths, _ := r.Graph.PathsOf(ctx, cl.ID)
		var hit []string
		for _, p := range paths {
			if policy.MatchAny(footprint, p) {
				hit = append(hit, p)
			}
		}
		if len(hit) == 0 {
			continue
		}
		st, _ := r.Graph.ClaimState(ctx, cl.ID)
		if st != "lost" && st != "revoked" {
			continue
		}
		h := HistoryOut{Claim: cl.ID, State: st, Paths: hit, Age: age(cl.Created, now)}
		switch st {
		case "lost":
			h.Reason = "superseded-by-admission: a sibling claim for the same intent was admitted"
		case "revoked":
			h.Reason = "revoked"
			if adm, _ := r.Graph.AdmissionFor(ctx, cl.ID); adm != nil {
				if rev, _ := r.Graph.RevocationFor(ctx, adm.ID); rev != nil {
					h.Reason = "revoked: " + str(rev.Pred()["reason"])
				}
			}
		}
		adv.History = append(adv.History, h)
	}
	if len(adv.History) == 0 {
		adv.HistoryEmpty = fmt.Sprintf("no lost or revoked claim touched these paths in the last %s", durationText(pol.AdviceLookback()))
	}
	// Tier the footprint would face.
	tier := classifyGlobs(pol, footprint)
	adv.Tier = tier.Name
	adv.Policy = policyRef(pol, tier.Name)
	// Leases the footprint requires.
	if pol.Lease != nil {
		for _, class := range pol.Lease.Paths {
			if !policy.Overlap(footprint, []string{class}) {
				continue
			}
			need := LeaseNeed{PathClass: class, TTL: durationText(pol.LeaseTTL())}
			// Name the concrete holder when one exists for a path in this class.
			r.Graph.Scan(ctx, "lease", func(l *graph.Node) error {
				p := str(l.Pred()["path"])
				if policy.Match(class, p) && policy.MatchAny(footprint, p) {
					if active, _ := r.Graph.ActiveLease(ctx, p); active != nil && active.ID == l.ID && str(active.Pred()["holder"]) != selfID {
						need.Path, need.Holder, need.Expires = p, str(active.Pred()["holder"]), str(active.Pred()["expires"])
					}
				}
				return nil
			})
			adv.Leases = append(adv.Leases, need)
		}
	}
	if len(adv.Leases) == 0 {
		adv.LeasesEmpty = "policy " + pol.Ref() + " declares no lease-protected path class overlapping this footprint"
	}
	return adv, nil
}

func classifyGlobs(pol *policy.Policy, footprint []string) *policy.Tier {
	last := &pol.Tiers[len(pol.Tiers)-1]
	for i := range pol.Tiers {
		t := &pol.Tiers[i]
		if t.Classify == nil || len(t.Classify.Paths) == 0 {
			continue
		}
		if policy.Overlap(t.Classify.Paths, footprint) {
			return t
		}
	}
	return last
}

// ---- leases (T-21) ----

func grantLease(ctx context.Context, r *repo.Repo, pol *policy.Policy, intentID, path, renews string) (LeaseOut, error) {
	class, ok := pol.LeaseProtected(path)
	if !ok {
		return LeaseOut{}, errs.New("E_SCHEMA", "path is not lease-protected by policy", path,
			"only path classes named in the policy's lease rule take leases (FR-103); policy "+pol.Ref()+" protects "+leaseClasses(pol),
			"jiv intend ... --lease <protected-path>")
	}
	if cur, _ := r.Graph.ActiveLease(ctx, path); cur != nil && str(cur.Pred()["holder"]) != intentID {
		return LeaseOut{}, errs.New("E_LEASE_HELD", "path is leased by another intent",
			fmt.Sprintf("%s held by %s until %s", path, str(cur.Pred()["holder"]), str(cur.Pred()["expires"])),
			"at most one active lease per path (FR-103)", "wait for expiry, or jiv intend --break "+cur.ID+" --reason <why> as the breakable_by role").
			With(map[string]any{"holder": str(cur.Pred()["holder"]), "expires": str(cur.Pred()["expires"]), "lease": cur.ID})
	}
	signer, err := r.Signer(r.Principal())
	if err != nil {
		return LeaseOut{}, err
	}
	now := r.Now()
	pred := map[string]any{"path_class": class, "path": path, "holder": intentID, "granted": rfc3339(now), "expires": rfc3339(now.Add(pol.LeaseTTL()))}
	if renews != "" {
		pred["renews"] = renews
	}
	n, err := r.Graph.Write(ctx, signer, "lease", []map[string]any{graph.SubjectOf("path", digest.SHA256([]byte(path)))}, pred)
	if err != nil {
		return LeaseOut{}, err
	}
	return LeaseOut{Lease: n.ID, Path: path, PathClass: class, Expires: pred["expires"].(string), State: "held"}, nil
}

func leaseClasses(pol *policy.Policy) string {
	if pol.Lease == nil {
		return "nothing"
	}
	return strings.Join(pol.Lease.Paths, ", ")
}

func leaseEvent(ctx context.Context, r *repo.Repo, leaseID, action string, seq int) error {
	signer, err := r.Signer(r.Principal())
	if err != nil {
		return err
	}
	_, err = r.Graph.Write(ctx, signer, "event", []map[string]any{graph.SubjectOfNode("lease", leaseID)}, map[string]any{
		"of": map[string]any{"kind": "lease", "id": leaseID}, "seq": seq, "at": r.NowString(),
		"tool": map[string]any{"name": "jiv"}, "action": action, "exit": 0,
	})
	return err
}

func leaseAction(ctx context.Context, r *repo.Repo, pol *policy.Policy, in IntendIn) (IntendOut, error) {
	switch {
	case in.Break != "":
		l, err := resolveNode(ctx, r, in.Break, "lease")
		if err != nil {
			return IntendOut{}, err
		}
		if in.Reason == "" {
			return IntendOut{}, errs.New("E_SCHEMA", "breaking a lease needs a reason", "reason", "the break is recorded as a ledger event with its reason (FR-103)", "jiv intend --break "+l.ID+" --reason \"holder abandoned\"")
		}
		role := ""
		if pol.Lease != nil {
			role = pol.Lease.BreakableBy
		}
		if role == "" || !hasRole(r.Principal(), role) {
			return IntendOut{}, errs.New("E_UNAUTHORIZED", "principal may not break leases", r.Principal(),
				"policy "+pol.Ref()+" allows only role "+orNone(role)+" to break a lease (rule 7)", "run as role:"+orNone(role)+" (JIV_PRINCIPAL=role:"+orNone(role)+")")
		}
		if err := leaseEvent(ctx, r, l.ID, "lease.break", 0); err != nil {
			return IntendOut{}, err
		}
		holder := str(l.Pred()["holder"])
		return intentSummary(ctx, r, pol, holder, map[string]any{"lease": l.ID, "action": "broken", "reason": in.Reason, "by": r.Principal()})
	case in.Release != "":
		intent, err := resolveNode(ctx, r, in.Release, "intent")
		if err != nil {
			return IntendOut{}, err
		}
		held, err := r.Graph.LeasesHeldBy(ctx, intent.ID)
		if err != nil {
			return IntendOut{}, err
		}
		var released []string
		for _, l := range held {
			if err := leaseEvent(ctx, r, l.ID, "lease.release", 0); err != nil {
				return IntendOut{}, err
			}
			released = append(released, l.ID)
		}
		extra := map[string]any{"action": "released", "leases": released}
		if len(released) == 0 {
			extra["leases_empty_because"] = "intent holds no active lease"
		}
		return intentSummary(ctx, r, pol, intent.ID, extra)
	default:
		intent, err := resolveNode(ctx, r, in.Renew, "intent")
		if err != nil {
			return IntendOut{}, err
		}
		if st, _ := r.Graph.IntentState(ctx, intent.ID); st != "open" {
			return IntendOut{}, errs.New("E_INTENT_CLOSED", "intent is not open", intent.ID+" is "+st, "closed intents hold no leases (FR-105)", "")
		}
		held, err := r.Graph.LeasesHeldBy(ctx, intent.ID)
		if err != nil {
			return IntendOut{}, err
		}
		var renewed []string
		for _, l := range held {
			nl, err := grantLease(ctx, r, pol, intent.ID, str(l.Pred()["path"]), l.ID)
			if err != nil {
				return IntendOut{}, err
			}
			renewed = append(renewed, nl.Lease)
		}
		extra := map[string]any{"action": "renewed", "leases": renewed}
		if len(renewed) == 0 {
			extra["leases_empty_because"] = "intent holds no active lease to renew"
		}
		return intentSummary(ctx, r, pol, intent.ID, extra)
	}
}

func intentSummary(ctx context.Context, r *repo.Repo, pol *policy.Policy, intentID string, extra map[string]any) (IntendOut, error) {
	n, err := r.Graph.Get(ctx, intentID)
	if err != nil {
		return IntendOut{}, err
	}
	st, _ := r.Graph.IntentState(ctx, n.ID)
	out := IntendOut{Intent: n.ID, Goal: str(n.Pred()["goal"]), Footprint: strs(n.Pred()["footprint"]), External: strs(n.Pred()["external"]),
		Parent: str(n.Pred()["parent"]), Principal: str(n.Pred()["principal"]), State: st, Created: n.Created, Leases: []LeaseOut{}, Extra: extra}
	if out.External == nil {
		out.External = []string{}
	}
	var parent *graph.Node
	if out.Parent != "" {
		parent, _ = r.Graph.Get(ctx, out.Parent)
	}
	out.Advice, err = advise(ctx, r, pol, n, out.Footprint, parent)
	if err != nil {
		return IntendOut{}, err
	}
	held, _ := r.Graph.LeasesHeldBy(ctx, n.ID)
	for _, l := range held {
		out.Leases = append(out.Leases, LeaseOut{Lease: l.ID, Path: str(l.Pred()["path"]), PathClass: str(l.Pred()["path_class"]), Expires: str(l.Pred()["expires"]), State: "held"})
	}
	return out, nil
}

func hasRole(principal, role string) bool {
	return principal == "role:"+role
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// ---- small helpers ----

func str(v any) string {
	s, _ := v.(string)
	return s
}

func strs(v any) []string {
	var out []string
	if a, ok := v.([]any); ok {
		for _, e := range a {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func appendUnique(list []string, s string) []string {
	if s == "" || s == ":" {
		return list
	}
	for _, e := range list {
		if e == s {
			return list
		}
	}
	return append(list, s)
}

func age(created string, now time.Time) string {
	t, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return "unknown"
	}
	return durationText(now.Sub(t))
}

func durationText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}
