package viewer

// The admit-reject diff (BUILD-PLAN §5 WS7.3): the sibling set compared
// through one /v0/compare call (read contract §3 admit-reject-diff,
// FR-704), so a reviewer chooses with evidence (US-4). The page renders
// what compare returns and nothing else (Article VI parity) — no
// viewer-side alignment, ranking or judgment.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	"jiv.dev/jiv"
	"jiv.dev/jiv/internal/errs"
)

// CompareAnswer is a decoded /v0/compare response: the SDK's frozen
// CompareOutput plus the steering note the wire carries alongside it.
type CompareAnswer struct {
	Out      jiv.CompareOutput
	Steering *Steering
}

// DecodeCompare decodes a /v0/compare response body into the SDK's
// CompareOutput shape (§2.2: the same type the registry emits, so a wire
// change fails here rather than drifting into the page).
func DecodeCompare(raw []byte) (CompareAnswer, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return CompareAnswer{}, errs.New("E_SCHEMA", "response is not a JSON object", "", fmt.Sprintf("decode: %v", err), "")
	}
	var ans CompareAnswer
	if s, ok := fields["_steering"]; ok {
		delete(fields, "_steering")
		st, err := decodeSteering(s)
		if err != nil {
			return CompareAnswer{}, err
		}
		ans.Steering = st
	}
	rest, err := json.Marshal(fields)
	if err != nil {
		return CompareAnswer{}, err
	}
	if err := json.Unmarshal(rest, &ans.Out); err != nil {
		return CompareAnswer{}, errs.New("E_SCHEMA", "response does not decode as the frozen CompareOut shape", "", fmt.Sprintf("decode: %v", err), "")
	}
	return ans, nil
}

// diffRow aligns one check id across the compared claims (FR-704: receipt
// states aligned by check id); cells follow the compared claims' order and
// are empty where the claim carries no receipt for the check.
type diffRow struct {
	Check string
	Cells []string
}

// diffClaim is one compared claim prepared for the template: the fields
// compare returned, nothing added.
type diffClaim struct {
	Claim, State, Producer string
	Paths                  []string
	Entities               []jiv.EntityOut
	EntitiesNote           string
	Cost                   *int
	Rationale              []jiv.RationaleOut

	EntitiesEmptyBecause        string
	ReceiptsByCheckEmptyBecause string
	RationaleEmptyBecause       string
}

// diffView maps the compare output onto the template view 1:1 (Article VI:
// the page adds no field the registry did not return).
type diffView struct {
	Claims []diffClaim
	Rows   []diffRow
}

// alignReceiptRows computes the check-id union in first-seen order across
// the compared claims; check ids sort within each claim because
// ReceiptsByCheck decodes to a Go map with no wire order to preserve.
func alignReceiptRows(out jiv.CompareOutput) []diffRow {
	rows := []diffRow{}
	idx := map[string]int{}
	for _, c := range out.PerClaim {
		checks := make([]string, 0, len(c.ReceiptsByCheck))
		for k := range c.ReceiptsByCheck {
			checks = append(checks, k)
		}
		sort.Strings(checks)
		for _, k := range checks {
			if _, ok := idx[k]; ok {
				continue
			}
			idx[k] = len(rows)
			rows = append(rows, diffRow{Check: k, Cells: make([]string, len(out.PerClaim))})
		}
	}
	for i, c := range out.PerClaim {
		for k, v := range c.ReceiptsByCheck {
			rows[idx[k]].Cells[i] = v
		}
	}
	return rows
}

// diffData prepares the template view from a compare output.
func diffData(out jiv.CompareOutput) *diffView {
	v := &diffView{Claims: make([]diffClaim, 0, len(out.PerClaim)), Rows: alignReceiptRows(out)}
	for _, c := range out.PerClaim {
		v.Claims = append(v.Claims, diffClaim{
			Claim: c.Claim, State: c.State, Producer: c.Producer,
			Paths: c.Paths, Entities: c.Entities, EntitiesNote: c.EntitiesNote,
			Cost: c.Cost, Rationale: c.Rationale,

			EntitiesEmptyBecause:        c.EntitiesEmptyBecause,
			ReceiptsByCheckEmptyBecause: c.ReceiptsByCheckEmptyBecause,
			RationaleEmptyBecause:       c.RationaleEmptyBecause,
		})
	}
	return v
}

// Diff renders the sibling diff page (§3 admit-reject-diff): the compared
// claims, the receipt-state table and one section per claim — the compare
// output's own fields, nothing the CLI does not also read.
func Diff(ans CompareAnswer) ([]byte, error) {
	data := &pageData{
		Title: "Sibling diff",
		Steer: ans.Steering,
		Diff:  diffData(ans.Out),
	}
	var buf bytes.Buffer
	if err := execute("diff", data, &buf); err != nil {
		return nil, err
	}
	if err := lintPage(buf.String()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// DiffError renders a failed compare with its teaching fields (FR-802) —
// the admit-reject-diff page's contract for stubs and errors (§7.5): the
// named teaching error, never an empty diff or a viewer-side
// reconstruction.
func DiffError(e *jiv.Error) ([]byte, error) {
	var buf bytes.Buffer
	if err := execute("error", &pageData{Title: "Sibling diff", Err: e}, &buf); err != nil {
		return nil, err
	}
	if err := lintPage(buf.String()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
