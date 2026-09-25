package jiv_test

// WS9.3 — fixture-driven conformance for the SDKs: a claim fixture produced
// by one SDK verifies under each of the others (SC-04's mechanism at SDK
// level, NFR-04). The Go SDK is the reference producer: it walks one claim's
// whole journey through the real action registry and the captured bodies are
// committed under clients/fixtures/sdk-go/ for the TypeScript and Python
// suites to verify. The reverse direction proves the input half: request
// bodies shaped by the contract's oracles are accepted by the same registry
// the two HTTP clients serialize against, and unknown fields fail closed
// with the FR-802 teaching shape.
//
// No live WS6 ledger server exists (BUILD-PLAN WS6), so "verify" at this
// layer means: the fixture decodes losslessly into each SDK's typed surface,
// re-encodes to the contract's canonical JSON identically, and the FR-802
// error shape travels intact across all three SDKs.

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jiv.dev/jiv"
	"jiv.dev/jiv/internal/canon"
	"jiv.dev/jiv/tools/gensdkfixtures/journey"
)

const fixturesDir = "clients/fixtures"

// journeyFixtures are the SDK-produced bodies, in the generator's
// normalization order (first-appearance order of normalized digests).
var journeyFixtures = []string{"intend.json", "claim.json", "verify.json", "admit.json", "error.not-implemented.json"}

func readFixture(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixturesDir, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return b
}

// The committed sdk-go bodies are what the reference SDK really produces:
// regenerating the journey must be byte-identical (regeneration is the only
// edit path — the fixtures are never hand-edited).
func TestSDKConformanceFixturesRegenerateByteIdentical(t *testing.T) {
	out := t.TempDir()
	if err := journey.Capture(out); err != nil {
		t.Fatal(err)
	}
	for _, name := range journeyFixtures {
		fresh, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatalf("regenerated journey is missing %s: %v", name, err)
		}
		committed := readFixture(t, "sdk-go/"+name)
		if !bytes.Equal(fresh, committed) {
			t.Errorf("clients/fixtures/sdk-go/%s is stale — regenerate with: go run ./tools/gensdkfixtures -out clients/fixtures/sdk-go", name)
		}
	}
}

// Every sdk-go body decodes losslessly through the SDK's public output types:
// a strict decode (unknown fields rejected, G-8) followed by RFC 8785
// canonicalization returns exactly the committed bytes.
func TestSDKJourneyFixturesDecodeThroughSDKTypes(t *testing.T) {
	for _, tc := range []struct {
		name string
		into any
	}{
		{"intend.json", &jiv.IntendOutput{}},
		{"claim.json", &jiv.ClaimOutput{}},
		{"verify.json", &jiv.VerifyOutput{}},
		{"admit.json", &jiv.AdmitOutput{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := readFixture(t, "sdk-go/"+tc.name)
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(tc.into); err != nil {
				t.Fatalf("the reference SDK's own output does not decode through its public types: %v", err)
			}
			reencoded, err := canon.Value(tc.into)
			if err != nil {
				t.Fatal(err)
			}
			want, err := canon.Bytes(raw)
			if err != nil {
				t.Fatalf("fixture is not valid JSON: %v", err)
			}
			if !bytes.Equal(reencoded, want) {
				t.Errorf("decode through %T is lossy:\n got %s\nwant %s", tc.into, reencoded, want)
			}
		})
	}
}

// The error body the SDK produced carries the full FR-802 teaching shape,
// decodes strictly into the SDK's typed error, and re-encodes to identical
// canonical bytes — the invariant the TS and Python suites assert from their
// side of the same file. The recorded oracles (clients/fixtures/*.json) are
// for the compare stub as recorded in WS9.2; the live registry now refuses
// the revoke verb (T-52) with the same E_NOT_IMPLEMENTED code but its own
// why/example, so equality is asserted against the shape's invariants, not
// another verb's recorded text.
func TestSDKErrorFixtureCarriesFR802(t *testing.T) {
	raw := readFixture(t, "sdk-go/error.not-implemented.json")
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var produced jiv.Error
	if err := dec.Decode(&produced); err != nil {
		t.Fatalf("the SDK-produced error does not decode through jiv.Error: %v", err)
	}
	for field, got := range map[string]string{
		"code": produced.Code, "message": produced.Message, "what_failed": produced.WhatFailed,
		"why": produced.Why, "example": produced.Example,
	} {
		if strings.TrimSpace(got) == "" {
			t.Errorf("FR-802 field %s is empty in the SDK-produced error", field)
		}
	}
	if produced.Code != "E_NOT_IMPLEMENTED" {
		t.Errorf("the stub error must fail closed with E_NOT_IMPLEMENTED, got %s", produced.Code)
	}
	reencoded, err := canon.Value(produced)
	if err != nil {
		t.Fatal(err)
	}
	want, err := canon.Bytes(raw)
	if err != nil {
		t.Fatalf("fixture is not valid JSON: %v", err)
	}
	if !bytes.Equal(reencoded, want) {
		t.Errorf("decode through jiv.Error is lossy:\n got %s\nwant %s", reencoded, want)
	}
}

// Request oracles: a contract-shaped request body serialized by the TS and
// Python suites' typed models is accepted by the registry, and the same body
// with an unknown field fails closed with E_SCHEMA carrying the teaching
// fields (Article VII, G-8, FR-802).
func TestRequestOraclesAcceptedByRegistry(t *testing.T) {
	client, _ := newClient(t)
	ctx := t.Context()

	accepted := readFixture(t, "intend.request.json")
	raw, err := client.InvokeJSON(ctx, "intend", json.RawMessage(accepted))
	if err != nil {
		t.Fatalf("the TS/Python request oracle is rejected by the reference registry: %v", err)
	}
	var out jiv.IntendOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("accepted oracle did not decode: %v", err)
	}
	if !strings.HasPrefix(out.Intent, "sha256:") {
		t.Fatalf("accepted oracle produced no intent id: %s", raw)
	}

	rejected := readFixture(t, "intend.request-unknown.json")
	_, err = client.InvokeJSON(ctx, "intend", json.RawMessage(rejected))
	if !jiv.IsErrorCode(err, "E_SCHEMA") {
		t.Fatalf("unknown-field oracle must fail closed with E_SCHEMA, got: %v", err)
	}
	var jivErr *jiv.Error
	if !errors.As(err, &jivErr) {
		t.Fatalf("error is not a *jiv.Error: %v", err)
	}
	for field, got := range map[string]string{
		"message": jivErr.Message, "what_failed": jivErr.WhatFailed, "why": jivErr.Why, "example": jivErr.Example,
	} {
		if strings.TrimSpace(got) == "" {
			t.Errorf("FR-802 field %s is empty on the E_SCHEMA refusal", field)
		}
	}
}
