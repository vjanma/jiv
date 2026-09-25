package verbs

// WS3.3 (EC-8, FR-701): the display slice. A signature made before
// revocation stays valid — historical records are never rewritten
// (Article V) — and why names the revocation with its time on the walked
// chain. The record written here is exactly what `jiv auth revoke`
// appends: an audit node with action token-revoke naming the pair.

import (
	"context"
	"strings"
	"testing"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/graph"
)

// revokeTokenFor appends the token-revoke audit record for one producer
// pair through the harness repo's bootstrap context — the same write `jiv
// auth revoke` performs — and returns the record's node id.
func revokeTokenFor(t *testing.T, h *harness, principal, agentID string, revokedAt time.Time, reason string) string {
	t.Helper()
	signer, err := h.repo.Signer(principal)
	if err != nil {
		t.Fatal(err)
	}
	n, err := h.repo.Graph.Write(context.Background(), signer, "audit",
		[]map[string]any{graph.SubjectOf("token", digest.SHA256([]byte("token:" + agentID)))},
		map[string]any{
			"caller":   principal,
			"target":   "token:" + agentID,
			"nodes":    []any{},
			"at":       revokedAt.UTC().Format(time.RFC3339),
			"result":   digest.SHA256([]byte("token-revocation " + principal + " " + agentID)),
			"action":   "token-revoke",
			"identity": map[string]any{"principal": principal, "agent": agentID},
			"detail":   reason,
		})
	if err != nil {
		t.Fatalf("token-revoke record refused: %v", err)
	}
	return n.ID
}

// producerOf reads a claim's producer pair straight from the ledger.
func producerOf(t *testing.T, h *harness, claimID string) (principal, agentID string) {
	t.Helper()
	cl, err := h.repo.Graph.Get(context.Background(), claimID)
	if err != nil {
		t.Fatal(err)
	}
	pr, _ := cl.Pred()["producer"].(map[string]any)
	return str(pr["principal"]), str(pr["agent_id"])
}

func signerRevoked(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	sr, ok := out["signer_revoked"].(map[string]any)
	if !ok {
		t.Fatalf("why output carries no signer_revoked object: %v", out)
	}
	return sr
}

// AC (EC-8): the signing identity is revoked after admission — the
// admission stands untouched, its signature stays valid, and why names
// the revocation with the revocation time on the walked chain.
func TestWhyDisplaysSignerRevokedAfterAdmission(t *testing.T) {
	h, _, claim1, admissionID, _, _ := buildAdmittedChain(t)
	principal, agentID := producerOf(t, h, claim1)
	revokedAt := time.Now().Add(time.Minute) // after the claim was recorded
	recordID := revokeTokenFor(t, h, principal, agentID, revokedAt, "session ended")

	out := whyAs(t, h, principal, claim1)
	sr := signerRevoked(t, out)
	if sr["principal"] != principal || sr["agent_id"] != agentID {
		t.Fatalf("signer_revoked names the wrong pair: %v", sr)
	}
	if sr["revoked_at"] != revokedAt.UTC().Format(time.RFC3339) {
		t.Fatalf("signer_revoked.revoked_at = %v, want %s (EC-8: with the revocation time)", sr["revoked_at"], revokedAt.UTC().Format(time.RFC3339))
	}
	if sr["reason"] != "session ended" || sr["record"] != recordID {
		t.Fatalf("signer_revoked reason/record: %v (want reason from record %s)", sr, recordID)
	}
	if note, _ := sr["note"].(string); !strings.Contains(note, "signer revoked after admission") {
		t.Fatalf("note does not carry the EC-8 wording: %q", note)
	}
	// The admission stands untouched (Article V: records are never
	// rewritten; revocation is display, not deletion).
	adm, ok := out["admission"].(map[string]any)
	if !ok || adm["admission"] != admissionID || adm["decision"] != "admit" {
		t.Fatalf("the admission did not stand: %v", out["admission"])
	}
	// The revocation record is part of the walked chain (FR-701: why
	// returns any revocation on a claim's chain).
	found := false
	for _, x := range out["chain"].([]any) {
		if x == recordID {
			found = true
		}
	}
	if !found {
		t.Fatalf("the revocation record %s is not in the walked chain: %v", recordID, out["chain"])
	}
}

// A claim that was never admitted gets its own honest wording: the
// signature predates revocation and stands, but "after admission" would
// be false.
func TestWhySignerRevokedWordingWithoutAdmission(t *testing.T) {
	h, _, _, _, _, claim2 := buildAdmittedChain(t)
	principal, agentID := producerOf(t, h, claim2)
	revokeTokenFor(t, h, principal, agentID, time.Now().Add(time.Minute), "offboarded")

	out := whyAs(t, h, principal, claim2)
	note := signerRevoked(t, out)["note"].(string)
	if !strings.Contains(note, "signer revoked after the claim was recorded") {
		t.Fatalf("note does not carry the no-admission wording: %q", note)
	}
	if strings.Contains(note, "signer revoked after admission") {
		t.Fatalf("note claims an admission that does not exist: %q", note)
	}
}

// The stale-view anomaly (contract §5): a record written after the
// revocation time could only come from a verifier that did not see the
// revocation. why says so instead of calling it revoked-after-admission.
func TestWhySignerRevokedBeforeRecordIsNamed(t *testing.T) {
	h, _, claim1, _, _, _ := buildAdmittedChain(t)
	principal, agentID := producerOf(t, h, claim1)
	revokeTokenFor(t, h, principal, agentID, time.Now().Add(-time.Hour), "backdated revocation")

	out := whyAs(t, h, principal, claim1)
	note := signerRevoked(t, out)["note"].(string)
	if !strings.Contains(note, "signer revoked before this claim was recorded") {
		t.Fatalf("note does not name the anomaly: %q", note)
	}
}

// Redaction (FR-703) covers the revocation display: a caller who may not
// see the claim must not learn its producer's revocation either.
func TestWhyRedactedHidesSignerRevocation(t *testing.T) {
	h, _, claim1, _, _, claim2 := buildAdmittedChain(t)
	principal, agentID := producerOf(t, h, claim1)
	revokeTokenFor(t, h, principal, agentID, time.Now().Add(time.Minute), "session ended")

	// The sibling producer walks claim1: the claim is redacted for it.
	_, callerAgent := producerOf(t, h, claim2)
	out := whyAs(t, h, callerAgent, claim1)
	if out["claim"].(map[string]any)["redacted"] != true {
		t.Fatalf("expected the redacted path, got: %v", out["claim"])
	}
	if _, present := out["signer_revoked"]; present {
		t.Fatalf("the redacted path leaks the signer revocation: %v", out["signer_revoked"])
	}
}
