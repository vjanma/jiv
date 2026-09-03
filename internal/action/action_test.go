package action

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"jiv.dev/jiv/internal/errs"
)

type echoIn struct {
	Goal  string   `json:"goal"`
	Items []string `json:"items,omitempty"`
}

type echoOut struct {
	Goal  string   `json:"goal"`
	Items []string `json:"items"`
}

func newTestRegistry(t *testing.T) *Registry {
	t.Helper()
	r := New()
	r.Register(Verb[echoIn, echoOut]{
		Name:    "intend",
		Summary: "test echo",
		Example: `jiv intend "goal"`,
		Run: func(c *Call, in echoIn) (echoOut, error) {
			if in.Goal == "" {
				return echoOut{}, errs.New("E_FOOTPRINT_EMPTY", "goal required", "goal", "why", "jiv intend x")
			}
			return echoOut{Goal: in.Goal, Items: in.Items}, nil
		},
	})
	return r
}

func TestExactlyEightVerbNames(t *testing.T) {
	want := []string{"intend", "adopt", "claim", "verify", "compare", "admit", "revoke", "why"}
	if strings.Join(Names(), ",") != strings.Join(want, ",") {
		t.Fatalf("verb names %v", Names())
	}
	r := New()
	defer func() {
		if recover() == nil {
			t.Fatal("registering a ninth verb did not panic (Article X)")
		}
	}()
	r.Register(Verb[echoIn, echoOut]{Name: "sync", Run: func(*Call, echoIn) (echoOut, error) { return echoOut{}, nil }})
}

func TestInvokeJSONInOut(t *testing.T) {
	r := newTestRegistry(t)
	out, err := r.Invoke(&Call{Ctx: context.Background()}, "intend", []byte(`{"goal":"g","items":["a"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var o echoOut
	if err := json.Unmarshal(out, &o); err != nil || o.Goal != "g" || len(o.Items) != 1 {
		t.Fatalf("%s %v", out, err)
	}
}

func TestUnknownFieldRejected(t *testing.T) {
	r := newTestRegistry(t)
	_, err := r.Invoke(&Call{Ctx: context.Background()}, "intend", []byte(`{"goal":"g","bogus":1}`))
	if !errs.Is(err, "E_SCHEMA") {
		t.Fatalf("want E_SCHEMA, got %v", err)
	}
	var e *errs.Error
	if !asErr(err, &e) || e.Example == "" || e.WhatFailed == "" || e.Why == "" {
		t.Fatalf("error lacks teaching fields: %+v", e)
	}
}

func TestMalformedJSONRejectedWithExample(t *testing.T) {
	r := newTestRegistry(t)
	_, err := r.Invoke(&Call{Ctx: context.Background()}, "intend", []byte(`{"goal":`))
	var e *errs.Error
	if !errs.Is(err, "E_SCHEMA") || !asErr(err, &e) || !strings.Contains(e.Example, "jiv intend") {
		t.Fatalf("got %v", err)
	}
}

func TestUnknownVerb(t *testing.T) {
	r := newTestRegistry(t)
	_, err := r.Invoke(&Call{Ctx: context.Background()}, "sync", []byte(`{}`))
	if !errs.Is(err, "E_UNKNOWN_VERB") {
		t.Fatalf("got %v", err)
	}
}

func TestUnregisteredVerbIsNotImplemented(t *testing.T) {
	r := newTestRegistry(t)
	_, err := r.Invoke(&Call{Ctx: context.Background()}, "compare", []byte(`{}`))
	if !errs.Is(err, "E_NOT_IMPLEMENTED") {
		t.Fatalf("got %v", err)
	}
}

func TestBudgetTruncatesWithSteering(t *testing.T) {
	r := newTestRegistry(t)
	items := make([]string, 400)
	for i := range items {
		items[i] = "item-number-" + strings.Repeat("x", 20)
	}
	in, _ := json.Marshal(echoIn{Goal: "g", Items: items})
	out, err := r.Invoke(&Call{Ctx: context.Background(), Budget: 200}, "intend", in)
	if err != nil {
		t.Fatal(err)
	}
	if EstimateTokens(out) > 260 {
		t.Fatalf("output %d tokens exceeds budget 200 by more than the steering allowance", EstimateTokens(out))
	}
	var o map[string]any
	if err := json.Unmarshal(out, &o); err != nil {
		t.Fatal(err)
	}
	st, ok := o["_steering"].(map[string]any)
	if !ok || st["omitted"] == nil || st["how"] == nil {
		t.Fatalf("no steering message in truncated output: %s", out)
	}
}

func TestEmptyResultSaysWhy(t *testing.T) {
	// An empty array in a result is annotated with a reason when the verb supplies one.
	out := Annotate(map[string]any{"receipts": []any{}}, map[string]string{"receipts": "no receipts recorded for this claim yet; run jiv verify"})
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), "receipts_empty_because") {
		t.Fatalf("%s", b)
	}
}

func asErr(err error, target **errs.Error) bool {
	e, ok := err.(*errs.Error)
	if ok {
		*target = e
	}
	return ok
}

func TestBudgetDropsNestedObjects(t *testing.T) {
	doc := map[string]any{"record": "chain", "claim": map[string]any{"claim": "sha256:abc", "state": "admitted"}}
	for i := 0; i < 12; i++ {
		doc[fmt.Sprintf("section%d", i)] = map[string]any{"a": strings.Repeat("x", 100), "b": map[string]any{"c": strings.Repeat("y", 100)}}
	}
	b, _ := json.Marshal(doc)
	out := Truncate(b, 150, "why")
	if EstimateTokens(out) > 150 {
		t.Fatalf("still %d tokens: %s", EstimateTokens(out), out)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if m["record"] != "chain" || m["claim"] == nil {
		t.Fatalf("headline fields lost: %s", out)
	}
	if len(m["_steering"].(map[string]any)["omitted"].(map[string]any)) == 0 {
		t.Fatalf("nothing reported omitted: %s", out)
	}
}
