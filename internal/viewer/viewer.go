// Package viewer renders the web ledger viewer's pages (BUILD-PLAN §5 WS7.2):
// read-only HTML projections of the registry's read responses, frozen in
// contracts/viewer/read-api.md (contracts-v0.3). Pages render what the ledger
// says — verdict text, coverage and redaction are carried, never recomputed —
// and nothing is rendered that the read shapes do not return (Article VI, XII).
package viewer

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"jiv.dev/jiv"
	"jiv.dev/jiv/internal/errs"
)

//go:embed testdata/*.json
var fixtureFS embed.FS

//go:embed static/viewer.css
var cssFS embed.FS

var fixtures = map[string][]byte{}

func init() {
	entries, err := fixtureFS.ReadDir("testdata")
	if err != nil {
		panic(err)
	}
	for _, e := range entries {
		b, err := fixtureFS.ReadFile("testdata/" + e.Name())
		if err != nil {
			panic(err)
		}
		fixtures[strings.TrimSuffix(e.Name(), ".json")] = b
	}
}

// fixture returns a hand-authored fixture by name (with or without the .json
// suffix). Fixtures stand in for the WS6 read API until it exists.
func fixture(name string) ([]byte, bool) {
	b, ok := fixtures[strings.TrimSuffix(name, ".json")]
	return b, ok
}

// ChainNode is one entry of the why chain: a node id, or the redacted stub
// the read contract freezes as {id, redacted: true} (§8.2).
type ChainNode struct {
	ID       string
	Redacted bool
}

// Steering carries the registry's budget-steering message when a response
// was truncated (§10).
type Steering struct {
	Omitted []string
	How     string
}

// OmittedList joins the omitted field names for rendering.
func (s *Steering) OmittedList() string { return strings.Join(s.Omitted, ", ") }

// WhyAnswer is a decoded /v0/why response: the SDK's frozen WhyOutput plus
// the chain entries, position nodes and steering note the wire carries
// alongside it.
type WhyAnswer struct {
	Out      jiv.WhyOutput
	Chain    []ChainNode
	Steering *Steering
	// Positions decoded by form (viewer contract §8.2): the DAG and sibling
	// views need ids even when a position arrived as a redacted stub, which
	// the typed fields cannot carry (their id keys are named
	// claim/intent/admission and the stub has none of them).
	Siblings  []SiblingNode
	Intent    *IntentNode
	Claim     *ClaimNode
	Admission *AdmissionNode
}

// SiblingNode is one entry of the siblings list: the sibling's id and state
// as carried, or the redaction stub.
type SiblingNode struct {
	ID       string
	State    string
	Redacted bool
}

// IntentNode is the why answer's intent position: id and redaction mark
// always; the frozen summary only when the position is visible.
type IntentNode struct {
	ID       string
	Redacted bool
	Summary  *jiv.IntentSummary
}

// ClaimNode is the why answer's claim position.
type ClaimNode struct {
	ID       string
	Redacted bool
	Summary  *jiv.ClaimSummary
}

// AdmissionNode is the why answer's admission position.
type AdmissionNode struct {
	ID       string
	Redacted bool
	Summary  *jiv.AdmissionOut
}

// DecodeWhy decodes a /v0/why response body. The output shape is the SDK's
// WhyOutput — the same type the registry emits — so a wire change fails here
// rather than drifting into the pages (§2.2). Chain entries decode by form
// (id, or {id, redacted: true}); unknown forms fail closed.
func DecodeWhy(raw []byte) (WhyAnswer, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return WhyAnswer{}, errs.New("E_SCHEMA", "response is not a JSON object", "", fmt.Sprintf("decode: %v", err), "")
	}
	var ans WhyAnswer
	if c, ok := fields["chain"]; ok {
		delete(fields, "chain")
		nodes, err := decodeChain(c)
		if err != nil {
			return WhyAnswer{}, err
		}
		ans.Chain = nodes
	}
	if s, ok := fields["siblings"]; ok {
		nodes, err := decodeSiblings(s)
		if err != nil {
			return WhyAnswer{}, err
		}
		ans.Siblings = nodes
	}
	if p, ok := fields["intent"]; ok {
		n, err := decodeIntent(p)
		if err != nil {
			return WhyAnswer{}, err
		}
		ans.Intent = n
	}
	if p, ok := fields["claim"]; ok {
		n, err := decodeClaim(p)
		if err != nil {
			return WhyAnswer{}, err
		}
		ans.Claim = n
	}
	if p, ok := fields["admission"]; ok {
		n, err := decodeAdmission(p)
		if err != nil {
			return WhyAnswer{}, err
		}
		ans.Admission = n
	}
	if s, ok := fields["_steering"]; ok {
		delete(fields, "_steering")
		st, err := decodeSteering(s)
		if err != nil {
			return WhyAnswer{}, err
		}
		ans.Steering = st
	}
	rest, err := json.Marshal(fields)
	if err != nil {
		return WhyAnswer{}, err
	}
	if err := json.Unmarshal(rest, &ans.Out); err != nil {
		return WhyAnswer{}, errs.New("E_SCHEMA", "response does not decode as the frozen WhyOutput shape", "", fmt.Sprintf("decode: %v", err), "")
	}
	return ans, nil
}

// decodeNode decodes one why position by form: the redacted stub
// {id, redacted: true} exactly as the read contract freezes it (§8.2), or
// a full object whose refKey field carries the node id. Any other form —
// including a redacted mark that is not true, or a stub carrying extra
// fields — fails closed: the viewer renders neither a guessed kind nor
// guessed content.
func decodeNode(raw json.RawMessage, refKey string) (id string, redacted bool, err error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", false, errs.New("E_SCHEMA", "position is not a JSON object", "", fmt.Sprintf("decode: %v", err), "")
	}
	if mark, ok := m["redacted"]; ok {
		_ = json.Unmarshal(m["id"], &id)
		var red bool
		_ = json.Unmarshal(mark, &red)
		if id == "" || !red || len(m) != 2 {
			return "", false, errs.New("E_SCHEMA", "position is neither a full node nor an {id, redacted: true} stub (viewer contract §8.2)", "", string(raw), "")
		}
		return id, true, nil
	}
	if _, ok := m[refKey]; !ok {
		return "", false, errs.New("E_SCHEMA", "position carries no "+refKey+" id and no redaction mark", "", string(raw), "")
	}
	if err := json.Unmarshal(m[refKey], &id); err != nil || id == "" {
		return "", false, errs.New("E_SCHEMA", "position's "+refKey+" id is not a string", "", string(raw), "")
	}
	return id, false, nil
}

// decodeSiblings decodes the siblings list by form; states come from the
// frozen SiblingOut shape for visible positions.
func decodeSiblings(raw json.RawMessage) ([]SiblingNode, error) {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errs.New("E_SCHEMA", "siblings is not an array of positions", "", fmt.Sprintf("decode: %v", err), "")
	}
	nodes := make([]SiblingNode, 0, len(entries))
	for _, e := range entries {
		id, red, err := decodeNode(e, "claim")
		if err != nil {
			return nil, err
		}
		if red {
			nodes = append(nodes, SiblingNode{ID: id, Redacted: true})
			continue
		}
		var s jiv.SiblingOut
		if err := json.Unmarshal(e, &s); err != nil {
			return nil, errs.New("E_SCHEMA", "sibling does not decode as the frozen SiblingOut shape", "", fmt.Sprintf("decode: %v", err), "")
		}
		nodes = append(nodes, SiblingNode{ID: id, State: s.State})
	}
	return nodes, nil
}

// decodeIntent decodes the why answer's intent position by form.
func decodeIntent(raw json.RawMessage) (*IntentNode, error) {
	id, red, err := decodeNode(raw, "intent")
	if err != nil {
		return nil, err
	}
	if red {
		return &IntentNode{ID: id, Redacted: true}, nil
	}
	var s jiv.IntentSummary
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, errs.New("E_SCHEMA", "intent does not decode as the frozen IntentSummary shape", "", fmt.Sprintf("decode: %v", err), "")
	}
	return &IntentNode{ID: id, Summary: &s}, nil
}

// decodeClaim decodes the why answer's claim position by form.
func decodeClaim(raw json.RawMessage) (*ClaimNode, error) {
	id, red, err := decodeNode(raw, "claim")
	if err != nil {
		return nil, err
	}
	if red {
		return &ClaimNode{ID: id, Redacted: true}, nil
	}
	var s jiv.ClaimSummary
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, errs.New("E_SCHEMA", "claim does not decode as the frozen ClaimSummary shape", "", fmt.Sprintf("decode: %v", err), "")
	}
	return &ClaimNode{ID: id, Summary: &s}, nil
}

// decodeAdmission decodes the why answer's admission position by form.
func decodeAdmission(raw json.RawMessage) (*AdmissionNode, error) {
	id, red, err := decodeNode(raw, "admission")
	if err != nil {
		return nil, err
	}
	if red {
		return &AdmissionNode{ID: id, Redacted: true}, nil
	}
	var s jiv.AdmissionOut
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, errs.New("E_SCHEMA", "admission does not decode as the frozen AdmissionOut shape", "", fmt.Sprintf("decode: %v", err), "")
	}
	return &AdmissionNode{ID: id, Summary: &s}, nil
}

// decodeSteering decodes the wire's _steering note (§10): what was omitted
// and the one how-message naming what to request instead.
func decodeSteering(raw json.RawMessage) (*Steering, error) {
	var st struct {
		Omitted []string `json:"omitted"`
		How     string   `json:"how"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, errs.New("E_SCHEMA", "_steering is not the frozen steering shape", "", fmt.Sprintf("decode: %v", err), "")
	}
	return &Steering{Omitted: st.Omitted, How: st.How}, nil
}

func decodeChain(raw json.RawMessage) ([]ChainNode, error) {
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errs.New("E_SCHEMA", "chain is not an array of chain entries", "", fmt.Sprintf("decode: %v", err), "")
	}
	nodes := make([]ChainNode, 0, len(entries))
	for _, e := range entries {
		var id string
		if err := json.Unmarshal(e, &id); err == nil {
			if id == "" {
				return nil, errs.New("E_SCHEMA", "chain entry is an empty id", "", string(e), "")
			}
			nodes = append(nodes, ChainNode{ID: id})
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(e, &m); err != nil {
			return nil, errs.New("E_SCHEMA", "chain entry is neither an id nor an {id, redacted: true} stub (viewer contract §8.2)", "", string(e), "")
		}
		id, _ = m["id"].(string)
		red, _ := m["redacted"].(bool)
		if id == "" || !red || len(m) != 2 {
			return nil, errs.New("E_SCHEMA", "chain entry is neither an id nor an {id, redacted: true} stub (viewer contract §8.2)", "", string(e), "")
		}
		nodes = append(nodes, ChainNode{ID: id, Redacted: true})
	}
	return nodes, nil
}

// rationaleEntry is one C-4 rationale assertion with its source label. The
// text is the ledger's verbatim entry; the label never replaces it.
type rationaleEntry struct {
	Text string
	Src  string // "producer-supplied" | "adapter-extracted" | "assertion"
}

func rationaleViews(texts []string) []rationaleEntry {
	out := make([]rationaleEntry, 0, len(texts))
	for _, s := range texts {
		switch {
		case strings.HasPrefix(s, "producer-supplied "):
			out = append(out, rationaleEntry{Text: s, Src: "producer-supplied"})
		case strings.HasPrefix(s, "adapter-extracted "):
			out = append(out, rationaleEntry{Text: s, Src: "adapter-extracted"})
		default:
			out = append(out, rationaleEntry{Text: s, Src: "assertion"})
		}
	}
	return out
}

// admissionView wraps AdmissionOut with the force-push reachability state
// resolved for the templates.
type admissionView struct {
	jiv.AdmissionOut
	Unreachable bool
}

func viewAdmission(a *jiv.AdmissionOut) *admissionView {
	if a == nil {
		return nil
	}
	v := &admissionView{AdmissionOut: *a}
	if v.Reachable != nil && !*v.Reachable {
		v.Unreachable = true
	}
	return v
}

type pageData struct {
	Title     string
	Ans       *WhyAnswer
	Adm       *admissionView
	Rationale []rationaleEntry
	Err       *jiv.Error
	// Steer is the response's budget-steering note, set for every page that
	// decodes a response — one partial renders it (§10).
	Steer *Steering
	// Dag and Diff carry the composed views the DAG and diff pages render.
	Dag  *DAGView
	Diff *diffView
}

// ClaimPacket renders the claim packet page (§5): intent, producer,
// authorship as carried, receipts with policy versions and the FR-408
// overlay, siblings, revocation and the chain strip.
func ClaimPacket(ans WhyAnswer) ([]byte, error) {
	return renderPage("claim-packet", "Claim packet", ans)
}

// Verdict renders the verdict page (§6): the admission's ledger text with
// the policy adjacency, force-push state and warnings.
func Verdict(ans WhyAnswer) ([]byte, error) {
	return renderPage("verdict", "Verdict", ans)
}

// Trace renders the trace timeline page (§9): coverage, C-4 rationale
// assertions and receipt events — the allowlisted read surface, nothing else.
func Trace(ans WhyAnswer) ([]byte, error) {
	return renderPage("trace", "Trace", ans)
}

// ErrorPage renders a failed read with its teaching fields (FR-802).
func ErrorPage(e *jiv.Error) ([]byte, error) {
	var buf bytes.Buffer
	if err := execute("error", &pageData{Title: "Error", Err: e}, &buf); err != nil {
		return nil, err
	}
	if err := lintPage(buf.String()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func renderPage(page, title string, ans WhyAnswer) ([]byte, error) {
	data := &pageData{
		Title: title,
		Ans:   &ans,
		Adm:   viewAdmission(ans.Out.Admission),
		Steer: ans.Steering,
	}
	if ans.Out.Claim != nil {
		data.Rationale = rationaleViews(ans.Out.Claim.Rationale)
	}
	var buf bytes.Buffer
	if err := execute(page, data, &buf); err != nil {
		return nil, err
	}
	// Fail closed rather than ship a page whose chrome restates a verdict.
	if err := lintPage(buf.String()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// FR-508, applied to the viewer the way verbs_test applies it to the verbs:
// no viewer chrome says verified, correct or safe — those words belong to
// policy verdicts, which pages render verbatim from the ledger's text.
var ledgerSpanRe = regexp.MustCompile(`<span class="jiv-ledger-text"[^>]*>[\s\S]*?</span>`)
var verdictWordRe = regexp.MustCompile(`(?i)\b(verified|correct|safe)\b`)

func lintPage(page string) error {
	stripped := ledgerSpanRe.ReplaceAllString(page, "")
	if m := verdictWordRe.FindString(stripped); m != "" {
		return fmt.Errorf("viewer chrome uses verdict word %q without a policy adjacent (FR-508)", m)
	}
	return nil
}

// Static serves the viewer stylesheet.
func Static() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		css, err := cssFS.ReadFile("static/viewer.css")
		if err != nil {
			http.Error(w, "stylesheet missing", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(css)
	})
}
