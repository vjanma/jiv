package errs

// Unit tests for the one error shape every jiv surface emits (FR-802,
// Article VI). The package's exported surface — the Error type and its
// Error/JSON methods, New/Newf/With constructors, and the Code/Is/Wrap/
// Internal helpers — had no direct tests.

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestErrorString(t *testing.T) {
	tests := []struct {
		name string
		err  *Error
		want string
	}{
		{
			name: "with what_failed",
			err:  New("E_SCHEMA", "two or more claims are required", "compare: got 1 claim", "why", "example"),
			want: "E_SCHEMA: two or more claims are required (compare: got 1 claim)",
		},
		{
			name: "without what_failed",
			err:  &Error{Code: "E_INTERNAL", Message: "an internal error occurred"},
			want: "E_INTERNAL: an internal error occurred",
		},
		{
			name: "empty error",
			err:  &Error{},
			want: ": ",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNewf(t *testing.T) {
	got := Newf("E_SCHEMA", "claims disagree", "the claim graph must be consistent", "example",
		"claim %s: expected %d refs, got %d", "abc123", 2, 1)
	want := "claim abc123: expected 2 refs, got 1"
	if got.WhatFailed != want {
		t.Errorf("WhatFailed = %q, want %q", got.WhatFailed, want)
	}
	if got.Code != "E_SCHEMA" || got.Message != "claims disagree" || got.Why != "the claim graph must be consistent" || got.Example != "example" {
		t.Errorf("Newf did not carry the other fields through: %+v", got)
	}
}

func TestWith(t *testing.T) {
	err := New("E_SCHEMA", "msg", "what", "why", "example")
	details := map[string]int{"claims": 1}
	returned := err.With(details)
	if returned != err {
		t.Fatal("With must return the same error for chaining")
	}
	if got, ok := err.Details.(map[string]int); !ok || got["claims"] != 1 {
		t.Errorf("Details = %v, want the attached map", err.Details)
	}
}

func TestCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "nil error", err: nil, want: ""},
		{name: "jiv error", err: New("E_SCHEMA", "m", "w", "y", "e"), want: "E_SCHEMA"},
		{
			name: "jiv error behind fmt.Errorf",
			err:  fmt.Errorf("while admitting: %w", New("E_SCHEMA", "m", "w", "y", "e")),
			want: "E_SCHEMA",
		},
		{name: "foreign error", err: errors.New("connection refused"), want: "E_INTERNAL"},
		{
			name: "foreign error behind fmt.Errorf",
			err:  fmt.Errorf("while admitting: %w", errors.New("connection refused")),
			want: "E_INTERNAL",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Code(tt.err); got != tt.want {
				t.Errorf("Code() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIs(t *testing.T) {
	err := New("E_SCHEMA", "m", "w", "y", "e")
	foreign := errors.New("connection refused")
	if !Is(err, "E_SCHEMA") {
		t.Error("Is(err, its own code) = false, want true")
	}
	if Is(err, "E_INTERNAL") {
		t.Error("Is(err, a different code) = true, want false")
	}
	if Is(nil, "E_SCHEMA") {
		t.Error("Is(nil, ...) = true, want false")
	}
	if !Is(foreign, "E_INTERNAL") {
		t.Error("Is(foreign, E_INTERNAL) = false, want true")
	}
	if Is(foreign, "E_SCHEMA") {
		t.Error("Is(foreign, a different code) = true, want false")
	}
	if !Is(fmt.Errorf("ctx: %w", err), "E_SCHEMA") {
		t.Error("Is(wrapped jiv error, its code) = false, want true")
	}
}

func TestWrap(t *testing.T) {
	t.Run("nil passthrough", func(t *testing.T) {
		if got := Wrap(nil, "E_SCHEMA", "m", "e"); got != nil {
			t.Errorf("Wrap(nil, ...) = %v, want nil", got)
		}
	})

	t.Run("foreign error becomes a named error keeping its text", func(t *testing.T) {
		orig := errors.New("connection refused")
		got := Wrap(orig, "E_FORGE", "the forge rejected the claim", "example")
		if got.Code != "E_FORGE" || got.Message != "the forge rejected the claim" || got.Example != "example" {
			t.Errorf("Wrap did not attach the given fields: %+v", got)
		}
		if got.WhatFailed != "connection refused" {
			t.Errorf("WhatFailed = %q, want the foreign error's own text", got.WhatFailed)
		}
		if got.Why == "" {
			t.Error("Wrap must explain why the text is the underlying report")
		}
	})

	t.Run("existing *Error preserved untouched", func(t *testing.T) {
		orig := New("E_SCHEMA", "m", "w", "y", "e")
		got := Wrap(fmt.Errorf("ctx: %w", orig), "E_FORGE", "m", "e")
		if got != orig {
			t.Fatalf("Wrap must return the original *Error, got %+v", got)
		}
		if got.Code != "E_SCHEMA" || got.WhatFailed != "w" || got.Example != "e" {
			t.Errorf("Wrap mutated the original error: %+v", got)
		}
	})
}

func TestJSON(t *testing.T) {
	t.Run("five required fields, no details", func(t *testing.T) {
		err := New("E_SCHEMA", "msg", "what", "why", "example")
		want := `{"code":"E_SCHEMA","message":"msg","what_failed":"what","why":"why","example":"example"}`
		if got := string(err.JSON()); got != want {
			t.Errorf("JSON() = %s, want %s", got, want)
		}
	})

	t.Run("details included when attached", func(t *testing.T) {
		err := New("E_SCHEMA", "msg", "what", "why", "example").With(map[string]any{"claims": 1})
		var back Error
		if err2 := json.Unmarshal(err.JSON(), &back); err2 != nil {
			t.Fatalf("JSON() is not valid JSON: %v", err2)
		}
		if back.Code != "E_SCHEMA" || back.Message != "msg" || back.WhatFailed != "what" || back.Why != "why" || back.Example != "example" {
			t.Errorf("round-trip lost fields: %+v", back)
		}
		details, ok := back.Details.(map[string]any)
		if !ok || details["claims"] != float64(1) {
			t.Errorf("round-trip Details = %#v, want the attached map", back.Details)
		}
	})
}

func TestInternal(t *testing.T) {
	orig := errors.New("index out of range")
	got := Internal(orig)
	if got.Code != "E_INTERNAL" {
		t.Errorf("Code = %q, want E_INTERNAL", got.Code)
	}
	if got.Message != "an internal error occurred" {
		t.Errorf("Message = %q, want the fixed internal message", got.Message)
	}
	if got.WhatFailed != "index out of range" {
		t.Errorf("WhatFailed = %q, want the original error text", got.WhatFailed)
	}
	if got.Example == "" || got.Why == "" {
		t.Errorf("Internal must fill the teaching fields: %+v", got)
	}
	if !Is(got, "E_INTERNAL") {
		t.Error("Internal's result must report E_INTERNAL via Is")
	}
}
