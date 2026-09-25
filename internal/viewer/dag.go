package viewer

// The DAG browser (BUILD-PLAN §5 WS7.3): the intent→claims→siblings graph
// for one anchor claim. The read contract (§3 dag-page) defines it as a
// composition of /v0/why calls — the registry has no list verb (§9.1), so
// the claim ids come from the anchor answer's siblings[]. States, verdicts
// and redaction render as carried; nothing is derived from git metadata
// (Article I) and a position the ledger marked redacted is never queried
// (§8.2 — per-node authorization is the ledger's decision).

import (
	"bytes"
	"context"
	"errors"

	"jiv.dev/jiv"
)

// DAGSibling is one composed sibling: the why answer, the teaching error a
// failed call returned, or the redaction stub the anchor already carried.
type DAGSibling struct {
	ID       string
	Ans      *WhyAnswer
	Err      *jiv.Error
	Redacted bool
}

// DAGView is the dag-page composition: the anchor's why answer plus one
// composed call per visible sibling id.
type DAGView struct {
	Anchor   WhyAnswer
	Siblings []DAGSibling
}

// ComposeDAG builds the DAG view for an anchor claim: why the anchor, then
// why each visible sibling id the anchor's answer carried. A redacted
// sibling stays a stub — never queried — and a failed sibling call is
// carried as its teaching error rather than dropped into silence (§3
// dag-page).
func ComposeDAG(ctx context.Context, c *ReadClient, anchor string) (DAGView, error) {
	ans, err := c.Why(ctx, anchor)
	if err != nil {
		return DAGView{}, err
	}
	view := DAGView{Anchor: ans}
	for _, s := range ans.Siblings {
		if s.Redacted {
			view.Siblings = append(view.Siblings, DAGSibling{ID: s.ID, Redacted: true})
			continue
		}
		sib, err := c.Why(ctx, s.ID)
		if err != nil {
			var re *ReadError
			if !errors.As(err, &re) {
				return DAGView{}, err
			}
			view.Siblings = append(view.Siblings, DAGSibling{ID: s.ID, Err: &re.Err})
			continue
		}
		view.Siblings = append(view.Siblings, DAGSibling{ID: s.ID, Ans: &sib})
	}
	return view, nil
}

// dagClaimCard is one claim's card in the graph view, prepared from the
// answer that described it (anchor or sibling). Redacted cards keep the id
// and the mark and nothing else; a card whose composed call failed carries
// the error's teaching fields (§3 dag-page).
type dagClaimCard struct {
	ID       string
	Redacted bool
	Err      *jiv.Error
	State    string
	Producer string
	Coverage string
	Created  string
	Decision string
	Verdict  string
	Policy   string
	Audit    string
}

// cardFrom prepares one claim card from a why answer.
func cardFrom(ans *WhyAnswer, id string) dagClaimCard {
	c := dagClaimCard{ID: id, Audit: ans.Out.Audit}
	if ans.Claim != nil && ans.Claim.Redacted {
		c.Redacted = true
		return c
	}
	if ans.Out.Claim != nil {
		c.State = ans.Out.Claim.State
		c.Producer = ans.Out.Claim.Producer
		c.Coverage = ans.Out.Claim.Coverage
		c.Created = ans.Out.Claim.Created
	}
	if ans.Admission != nil && !ans.Admission.Redacted && ans.Admission.Summary != nil {
		c.Decision = ans.Admission.Summary.Decision
		c.Verdict = ans.Admission.Summary.Text
		c.Policy = ans.Admission.Summary.Policy.String()
	}
	return c
}

// Cards orders the graph: the anchor first, then the siblings in the
// anchor's answer order — the ledger's order, never a viewer ranking.
func (v *DAGView) Cards() []dagClaimCard {
	cards := make([]dagClaimCard, 0, 1+len(v.Siblings))
	if v.Anchor.Out.Claim != nil || (v.Anchor.Claim != nil && v.Anchor.Claim.Redacted) {
		id := ""
		if v.Anchor.Claim != nil {
			id = v.Anchor.Claim.ID
		} else if v.Anchor.Out.Claim != nil {
			id = v.Anchor.Out.Claim.Claim
		}
		cards = append(cards, cardFrom(&v.Anchor, id))
	}
	for _, s := range v.Siblings {
		switch {
		case s.Redacted:
			cards = append(cards, dagClaimCard{ID: s.ID, Redacted: true})
		case s.Err != nil:
			cards = append(cards, dagClaimCard{ID: s.ID, Err: s.Err})
		default:
			cards = append(cards, cardFrom(s.Ans, s.ID))
		}
	}
	return cards
}

// DAG renders the dag page (§3 dag-page): the anchor's intent, then the
// claim cards with states as carried, and the chain strip and warnings of
// the anchor's answer.
func DAG(view DAGView) ([]byte, error) {
	data := &pageData{
		Title: "DAG",
		Ans:   &view.Anchor,
		Steer: view.Anchor.Steering,
		Dag:   &view,
	}
	var buf bytes.Buffer
	if err := execute("dag", data, &buf); err != nil {
		return nil, err
	}
	if err := lintPage(buf.String()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
