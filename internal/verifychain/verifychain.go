// Package verifychain answers one question offline (WS1.2, NFR-03, G-7):
// is this ledger's hash chain intact, and does every node's DSSE
// envelope verify against a supplied public key bundle?
//
// It reads only the SQLite ledger file and explicitly supplied public
// keys — no graph indexes, no policy state, no private keystore — and
// fails closed (Article VII): the first broken link, digest mismatch, or
// unresolvable signer is the verdict. The independent twin of this walk
// lives in tools/verifychain/verifychain.py (pure python3 stdlib, no
// shared code); both check the same public formulas so neither is the
// implementation reading its own output.
package verifychain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/sign"
)

// Options configures one offline verification run. Keys nil means chain
// integrity only; signatures are reported unchecked, never assumed good.
type Options struct {
	// Keys resolves signer identities to public keys. Only keys in the
	// bundle count: an unresolvable signer fails closed.
	Keys sign.KeyResolver
	// KeysSource names the bundle for the report.
	KeysSource string
}

// NodeResult is one node's line of the report.
type NodeResult struct {
	Seq        int64    `json:"seq"`
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Prev       string   `json:"prev"`
	Chain      string   `json:"chain"`
	Signatures string   `json:"signatures"`
	Signers    []string `json:"signers,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// Report is the JSON shape of one verification run. Chain and signature
// checks are reported separately: chain integrity is content math; a
// signature verdict is only honest when a key bundle was supplied.
type Report struct {
	Ledger            string       `json:"ledger"`
	Nodes             int64        `json:"nodes"`
	Head              string       `json:"head,omitempty"`
	HeadSeq           int64        `json:"head_seq,omitempty"`
	Chain             string       `json:"chain"`
	SignaturesChecked bool         `json:"signatures_checked"`
	SignaturesOK      int          `json:"signatures_ok,omitempty"`
	KeysSource        string       `json:"keys_source,omitempty"`
	PerNode           []NodeResult `json:"per_node,omitempty"`
	OK                bool         `json:"ok"`
	Error             string       `json:"error,omitempty"`
	Detail            string       `json:"detail,omitempty"`
	Text              string       `json:"text"`
}

// Run walks the ledger in sequence order and returns the report. The
// error return is reserved for harness failures (unreadable file, no
// ledger schema); every verification verdict — including E_CORRUPT —
// arrives in the Report, so a caller can always render one.
func Run(_ context.Context, path string, opts Options) (Report, error) {
	rep := Report{Ledger: path, Chain: "ok", KeysSource: opts.KeysSource, SignaturesChecked: opts.Keys != nil}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return rep, errs.New("E_SCHEMA", "no ledger at "+path, "--ledger names a file that does not exist",
				"verify-chain reads an existing ledger; it never creates one",
				"jiv verify-chain --ledger .jiv/ledger.db --keys keys.public.json")
		}
		return rep, errs.Internal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return rep, errs.Internal(err)
	}
	defer db.Close()
	if err := probeSchema(db); err != nil {
		return rep, err
	}

	walk(db, &rep, opts)
	headCheck(db, &rep)
	rep.OK = rep.Chain == "ok" && rep.Error == ""
	if len(rep.PerNode) > 0 {
		last := rep.PerNode[len(rep.PerNode)-1]
		rep.Head, rep.HeadSeq = last.ID, last.Seq
	}
	rep.Text = text(rep)
	return rep, nil
}

// probeSchema refuses to call any file a ledger that lacks the two tables
// the walk reads — a text file or an unrelated database is not verified.
func probeSchema(db *sql.DB) error {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('nodes', 'head')`)
	if err != nil {
		return errs.New("E_CORRUPT", "not a readable SQLite ledger", err.Error(),
			"verify-chain reads jiv's SQLite ledger format", "pass --ledger .jiv/ledger.db")
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		seen++
	}
	if seen == 2 {
		return nil
	}
	return errs.New("E_CORRUPT", "this file is not a jiv ledger", "the file has no jiv ledger schema (nodes/head tables)",
		"verify-chain reads jiv's SQLite ledger format", "pass --ledger .jiv/ledger.db")
}

// walk applies the chain and signature checks in sequence order, filling
// rep.PerNode with one result per node it reached. A chain break stops
// the walk at the first bad sequence: no later node can be trusted once
// a link fails.
func walk(db *sql.DB, rep *Report, opts Options) {
	rows, err := db.Query(`SELECT seq, id, kind, prev, envelope, statement, chain FROM nodes ORDER BY seq`)
	if err != nil {
		rep.Chain, rep.Error, rep.Detail = "corrupt", "E_CORRUPT", "ledger rows unreadable: "+err.Error()
		return
	}
	defer rows.Close()

	// wantPrev/running start empty for the genesis node; wantSeq starts
	// at 1 and must increase by one per row (deletions leave gaps).
	wantPrev, running, wantSeq := "", "", int64(1)
	for rows.Next() {
		var (
			seq                   int64
			id, kind, prev, chain string
			envelope, statement   []byte
		)
		if err := rows.Scan(&seq, &id, &kind, &prev, &envelope, &statement, &chain); err != nil {
			rep.Chain, rep.Error, rep.Detail = "corrupt", "E_CORRUPT", "row unreadable: "+err.Error()
			return
		}
		rep.Nodes++
		pn := NodeResult{Seq: seq, ID: id, Kind: kind, Prev: prev, Chain: "ok", Signatures: "unchecked"}

		fail := func(detail string) {
			pn.Chain, pn.Error = "corrupt", detail
			rep.PerNode = append(rep.PerNode, pn)
			rep.Chain, rep.Error, rep.Detail = "corrupt", "E_CORRUPT", fmt.Sprintf("first bad sequence %d: %s", seq, detail)
		}

		switch {
		case seq != wantSeq:
			fail(fmt.Sprintf("sequence numbering gap (want %d)", wantSeq))
			return
		case prev != wantPrev:
			fail(fmt.Sprintf("prev does not name %s of the previous node", orGenesis(wantPrev)))
			return
		case id != digest.NodeID(statement):
			fail("node id does not match the digest of its stored statement")
			return
		}
		sum := sha256.Sum256([]byte(running + id))
		if chain != hex.EncodeToString(sum[:]) {
			fail("chain hash does not match sha256(prev chain hash + node id)")
			return
		}
		wantPrev, running, wantSeq = id, chain, seq+1

		if opts.Keys != nil {
			checkSignatures(envelope, statement, &pn, opts, rep)
		}
		rep.PerNode = append(rep.PerNode, pn)
		if rep.Error != "" {
			return
		}
	}
}

// checkSignatures verifies every DSSE signature on one node against the
// supplied public keys and the envelope's payload against the stored
// statement bytes. A failure records the first error; the walk stops.
func checkSignatures(envelope, statement []byte, pn *NodeResult, opts Options, rep *Report) {
	env, err := sign.ParseEnvelope(envelope)
	if err != nil {
		pn.Signatures = "bad"
		rep.Error, rep.Detail = "E_CORRUPT", fmt.Sprintf("sequence %d: envelope is not a valid DSSE envelope: %s", pn.Seq, err.Error())
		return
	}
	payload, signers, err := sign.Verify(env, opts.Keys)
	if err != nil {
		pn.Signatures = "bad"
		code := errs.Code(err)
		if code == "E_UNKNOWN_SIGNER" {
			pn.Signatures = "unknown_signer"
		}
		rep.Error, rep.Detail = code, fmt.Sprintf("sequence %d: %s", pn.Seq, err.Error())
		return
	}
	if !bytes.Equal(payload, statement) {
		pn.Signatures = "bad"
		rep.Error, rep.Detail = "E_CORRUPT", fmt.Sprintf("sequence %d: envelope payload does not match the stored statement", pn.Seq)
		return
	}
	pn.Signatures, pn.Signers = "ok", signers
	rep.SignaturesOK += len(signers)
}

// headCheck confirms the derived head row still matches the last node —
// drift there is corruption of derived state (NFR-02), not a chain break.
func headCheck(db *sql.DB, rep *Report) {
	if rep.Chain != "ok" || rep.Error != "" {
		return
	}
	var seq int64
	var id string
	err := db.QueryRow(`SELECT seq, id FROM head WHERE one = 1`).Scan(&seq, &id)
	switch {
	case err == sql.ErrNoRows:
		if rep.Nodes != 0 {
			rep.Error, rep.Detail = "E_CORRUPT", "the head table has no row but the ledger has nodes"
		}
		return
	case err != nil:
		rep.Error, rep.Detail = "E_CORRUPT", "head table unreadable: "+err.Error()
		return
	}
	if rep.Nodes == 0 {
		rep.Error, rep.Detail = "E_CORRUPT", "the head table names a node but the ledger is empty"
		return
	}
	last := rep.PerNode[len(rep.PerNode)-1]
	if seq != last.Seq || id != last.ID {
		rep.Error, rep.Detail = "E_CORRUPT",
			fmt.Sprintf("head points at sequence %d (%s); the last node is %d (%s)", seq, id, last.Seq, last.ID)
	}
}

// text renders the one-line verdict.
func text(rep Report) string {
	switch {
	case rep.Chain != "ok":
		return fmt.Sprintf("chain corrupt: %s", rep.Detail)
	case rep.Error != "":
		return fmt.Sprintf("signature check failed: %s", rep.Detail)
	case rep.SignaturesChecked:
		return fmt.Sprintf("chain ok: %d nodes, %d signatures ok against the key bundle (offline)", rep.Nodes, rep.SignaturesOK)
	default:
		return fmt.Sprintf("chain ok: %d nodes; signatures unchecked (no key bundle supplied)", rep.Nodes)
	}
}

func orGenesis(prev string) string {
	if prev == "" {
		return "genesis (empty)"
	}
	return prev
}

// bundleFromBytes parses bundle bytes; unknown fields are rejected
// (Article VII).
func bundleFromBytes(b []byte) (sign.KeyResolver, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var bundle struct {
		Keys []sign.BundleKey `json:"keys"`
	}
	if err := dec.Decode(&bundle); err != nil {
		return nil, errs.New("E_SCHEMA", "key bundle is not a jiv public bundle", err.Error(),
			"the bundle is {\"keys\":[{identity, issuer, algorithm, public}]} — produced by jiv key-export",
			`{"keys":[{"identity":"user:x","issuer":"local-dev","algorithm":"ed25519","public":"<base64>"}]}`)
	}
	m := make(map[string]string, len(bundle.Keys))
	for _, k := range bundle.Keys {
		if k.Identity == "" || k.Public == "" || k.Algorithm != "ed25519" {
			return nil, errs.New("E_SCHEMA", "key bundle entry is incomplete", fmt.Sprintf("%+v", k),
				"every entry needs identity, public, and algorithm ed25519", "regenerate the bundle with jiv key-export")
		}
		m[k.Identity] = k.Public
	}
	return sign.StaticKeys(m)
}

// LoadBundle parses a public key bundle written by jiv key-export.
func LoadBundle(path string) (sign.KeyResolver, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.New("E_SCHEMA", "no key bundle at "+path, "--keys names a file that does not exist",
			"produce one with jiv key-export --out keys.public.json", "jiv key-export --out keys.public.json")
	}
	return bundleFromBytes(b)
}
