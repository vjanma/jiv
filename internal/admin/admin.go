// Package admin is the development/test bootstrap family that makes crafted
// ledger preconditions reachable through the public CLI. Its single command,
// append-envelope, appends a raw DSSE envelope so the conformance suite can
// bring any jiv binary to fixture states the eight verbs cannot construct —
// forged claims, tampered chains, adversarial ledger prefixes.
//
// admin is not an agent-facing verb. Article X governs the eight-verb action
// registry; admin — like init, version and help — is a bootstrap family that
// refuses to run outside a conformance-marked repository (the reading is
// recorded in the suite spec §3 and QUESTIONS.md Q13). Every seeded node
// gains an admin_seeds audit row; the normal verb path never touches the
// admin path.
package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
	"jiv.dev/jiv/internal/repo"
)

// Result is what AppendEnvelope reports.
type Result struct {
	NodeID string `json:"node_id"`
	Kind   string `json:"kind"`
	Seq    int64  `json:"seq"`
	Seeded bool   `json:"seeded"`
	Raw    bool   `json:"raw"`
}

// auditSQL defines admin_seeds; created on first seed. The table lives on
// the ledger connection next to the graph indexes.
const auditSQL = `
CREATE TABLE IF NOT EXISTS admin_seeds (
  node_id TEXT PRIMARY KEY,
  seq     INTEGER NOT NULL,
  seeded  INTEGER NOT NULL DEFAULT 1,
  raw     INTEGER NOT NULL,
  at      TEXT NOT NULL
);`

// Require refuses admin commands outside a conformance-marked repository.
func Require(r *repo.Repo) error {
	if r.ConformanceMarked() {
		return nil
	}
	return errs.New("E_CONFORMANCE_REQUIRED", "admin commands refuse to run outside a conformance-marked repository",
		filepath.Join(".jiv", "conformance")+" does not exist in this repository",
		"the admin family seeds ledger preconditions for the conformance suite; it is a development/test bootstrap family (like init, version and help), never agent-facing — the Article X reading is recorded in the suite spec §3 and QUESTIONS.md Q13",
		"jiv init --conformance")
}

// AppendEnvelope is the admin seed surface: it appends one DSSE envelope.
// Default mode verifies schema, signature and chain continuity — the graph's
// normal node validation — before appending; raw mode appends without node
// validation, constructing invalid stored states for NFR-02 corruption
// fixtures. Every seeded node gains an admin_seeds audit row; the audit
// insert follows the (already atomic) node append, and a failed audit insert
// aborts the command with the error surfaced.
func AppendEnvelope(ctx context.Context, r *repo.Repo, envelope []byte, raw bool) (Result, error) {
	if err := Require(r); err != nil {
		return Result{}, err
	}
	if len(envelope) == 0 {
		return Result{}, errs.New("E_SCHEMA", "no envelope on stdin",
			"admin append-envelope reads exactly one DSSE envelope from stdin",
			"the seed surface appends raw envelopes; there is nothing to append",
			"jiv admin append-envelope < envelope.json")
	}
	if raw {
		return appendRaw(ctx, r, envelope)
	}
	n, err := r.Graph.Append(ctx, envelope)
	if err != nil {
		return Result{}, err
	}
	if err := recordSeed(r, n.ID, n.Seq, false); err != nil {
		return Result{}, err
	}
	return Result{NodeID: n.ID, Kind: n.Kind, Seq: n.Seq, Seeded: true}, nil
}

// rawEnvelope is the minimal shape raw mode reads: the payload to store. No
// other field is checked — raw mode exists to construct states that fail
// validation.
type rawEnvelope struct {
	Payload string `json:"payload"`
}

// appendRaw stores the envelope's payload bytes without node validation. The
// node id is derived from the payload bytes as stored, so verification still
// holds; classes that break the chain (a prev that is not the head, a
// payload that is no node at all) are exactly the point.
func appendRaw(ctx context.Context, r *repo.Repo, envelope []byte) (Result, error) {
	var re rawEnvelope
	if err := json.Unmarshal(envelope, &re); err != nil {
		return Result{}, errs.New("E_SCHEMA", "envelope is not valid JSON", err.Error(),
			"--raw skips node validation but still stores a payload from an envelope",
			"jiv admin append-envelope --raw < envelope.json")
	}
	payload, err := base64.StdEncoding.DecodeString(re.Payload)
	if err != nil {
		return Result{}, errs.New("E_SCHEMA", "envelope payload is not base64", err.Error(),
			"DSSE payloads are base64; --raw still requires one to store",
			"jiv admin append-envelope --raw < envelope.json")
	}
	id := digest.NodeID(payload)
	kind, prev, created := describeRaw(payload, r.NowString())
	row, err := r.Ledger.AppendRaw(ctx, ledger.Entry{
		ID: id, Kind: kind, Prev: prev, Envelope: envelope, Statement: payload, Created: created,
	})
	if err != nil {
		return Result{}, err
	}
	if err := recordSeed(r, row.ID, row.Seq, true); err != nil {
		return Result{}, err
	}
	return Result{NodeID: row.ID, Kind: row.Kind, Seq: row.Seq, Seeded: true, Raw: true}, nil
}

// describeRaw extracts the kind, prev and created fields a stored row carries
// from the raw payload when they are discoverable, with inert defaults when
// they are not (the payload may be no valid node at all — that is the point
// of raw mode).
func describeRaw(statement []byte, now string) (kind, prev, created string) {
	var probe struct {
		PredicateType string `json:"predicateType"`
		Predicate     struct {
			Prev    *string `json:"prev"`
			Created *string `json:"created"`
		} `json:"predicate"`
	}
	if json.Unmarshal(statement, &probe) != nil || probe.PredicateType == "" {
		return "unknown", "", now
	}
	kind = "unknown"
	for _, k := range []string{"intent", "attempt", "claim", "receipt", "admission", "revocation", "lease", "event", "audit", "policy-node"} {
		if probe.PredicateType == "https://jiv.dev/"+k+"/v0" {
			kind = k
			break
		}
	}
	if probe.Predicate.Prev != nil {
		prev = *probe.Predicate.Prev
	}
	if probe.Predicate.Created != nil {
		created = *probe.Predicate.Created
	}
	return kind, prev, created
}

// recordSeed writes the audit row marking the node as admin-seeded.
func recordSeed(r *repo.Repo, nodeID string, seq int64, raw bool) error {
	if err := r.Ledger.Exec(auditSQL); err != nil {
		return err
	}
	rawInt := 0
	if raw {
		rawInt = 1
	}
	if _, err := r.Ledger.DB().Exec(`INSERT INTO admin_seeds (node_id, seq, seeded, raw, at) VALUES (?, ?, 1, ?, ?)`,
		nodeID, seq, rawInt, r.NowString()); err != nil {
		return errs.Internal(err)
	}
	return nil
}
