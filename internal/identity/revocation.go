package identity

// Token revocations as ledger state (WS3.3, contract §5, T-52). A
// revocation is an audit node with action "token-revoke" naming the
// principal+agent pair in `identity`, the revocation time in `at`, and
// the reason in `detail`. The list is read back from the ledger, so it
// is distributed with the ledger itself — local verification sees
// revocations without a network round trip; the server distribution path
// (WS6) reads the same rows.

import (
	"context"
	"encoding/json"
	"time"

	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/ledger"
)

// auditStatement is the slice of an in-toto statement the revocation
// reader needs.
type auditStatement struct {
	PredicateType string         `json:"predicateType"`
	Predicate     map[string]any `json:"predicate"`
}

// TokenRevocations reads every token-revocation record from the ledger,
// in sequence order. Plain why audits carry no action and are not
// revocations; a record whose shape is unreadable is corruption (fail
// closed, never skip — NFR-02).
func TokenRevocations(ctx context.Context, store ledger.Store) ([]RevocationRecord, error) {
	var recs []RevocationRecord
	err := store.Scan(ctx, "audit", func(row ledger.Row) error {
		var stmt auditStatement
		if err := json.Unmarshal(row.Statement, &stmt); err != nil {
			return errs.Newf("E_CORRUPT", "an audit statement is unreadable",
				"the ledger's audit trail must be readable to know which tokens are revoked; refuse the ledger rather than guess (NFR-02)",
				"re-clone the repository or restore the ledger", "audit node %d: %v", row.Seq, err)
		}
		if stringAt(stmt.Predicate, "action") != "token-revoke" {
			return nil
		}
		at, err := timeAt(stmt.Predicate, "at")
		if err != nil {
			return errs.Newf("E_CORRUPT", "a token-revocation record carries no readable time",
				"the revocation time decides refusal (contract §5); a record without one cannot govern anything",
				"re-clone the repository or restore the ledger", "audit node %d", row.Seq)
		}
		recs = append(recs, RevocationRecord{
			Principal: identityAt(stmt.Predicate, "principal"),
			AgentID:   identityAt(stmt.Predicate, "agent"),
			RevokedAt: at.UTC(),
			Reason:    stringAt(stmt.Predicate, "detail"),
			Node:      row.ID,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return recs, nil
}

// LedgerRevocations builds the RevocationLookup the write-path verifier
// consults: the earliest revocation record for a pair governs — once
// revoked, the token is revoked from that instant on (contract §5).
func LedgerRevocations(ctx context.Context, store ledger.Store) (RevocationLookup, error) {
	recs, err := TokenRevocations(ctx, store)
	if err != nil {
		return nil, err
	}
	earliest := map[string]RevocationRecord{}
	for _, r := range recs {
		key := r.Principal + " " + r.AgentID
		if cur, ok := earliest[key]; !ok || r.RevokedAt.Before(cur.RevokedAt) {
			earliest[key] = r
		}
	}
	return func(principal, agentID string) (*RevocationRecord, bool) {
		r, ok := earliest[principal+" "+agentID]
		if !ok {
			return nil, false
		}
		return &r, true
	}, nil
}

func stringAt(pred map[string]any, key string) string {
	s, _ := pred[key].(string)
	return s
}

func timeAt(pred map[string]any, key string) (time.Time, error) {
	return time.Parse(time.RFC3339, stringAt(pred, key))
}

// identityAt reads predicate.identity.<key> — the pair a revocation names.
func identityAt(pred map[string]any, key string) string {
	id, _ := pred["identity"].(map[string]any)
	s, _ := id[key].(string)
	return s
}
