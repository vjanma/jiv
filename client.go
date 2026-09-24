package jiv

import (
	"context"
	"encoding/json"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/verbs"
)

// Client is an open jiv repository. Its methods are the eight verbs of the
// action registry (Article X); create one with [Init] or [Open] and [Close]
// it when done. A Client is a handle over one local ledger: one call at a
// time from a goroutine is the tested path.
type Client struct {
	repo *repo.Repo
}

// Init bootstraps .jiv/ in the git repository containing dir — the ledger
// database, the key store, the check directory — and returns the open
// Client plus the init report. The report carries root, ledger, principal,
// durable_ref, created (paths made this call) and policy, the same JSON the
// jiv init command prints. Init is idempotent and creates no ledger nodes
// (Article X: bootstrap, not a verb).
func Init(dir string, opts InitOptions) (*Client, InitResult, error) {
	r, out, err := repo.Init(dir, opts)
	if err != nil {
		return nil, nil, err
	}
	return &Client{repo: r}, InitResult(out), nil
}

// Open returns a Client for an already-initialized jiv repository containing
// dir. It fails with E_NOT_INITIALIZED when there is no .jiv/config.json —
// run [Init] first.
func Open(dir string) (*Client, error) {
	r, err := repo.Open(dir)
	if err != nil {
		return nil, err
	}
	return &Client{repo: r}, nil
}

// Close releases the repository's ledger. The Client is unusable afterwards.
func (c *Client) Close() error { return c.repo.Close() }

// callSettings is the mutable form of one call's options.
type callSettings struct {
	budget int
}

// CallOption adjusts a single [Client.InvokeJSON] call.
type CallOption func(*callSettings)

// WithBudget bounds one call's JSON output to roughly tokens tokens
// (FR-803): an oversized output is truncated — the largest arrays and
// strings first, then whole top-level fields, never the headline fields —
// and a _steering object is appended naming what was omitted and how to
// request it. It applies to [Client.InvokeJSON]; the typed verb methods
// decode into complete structs, where silent truncation would be a
// correctness hazard, not a courtesy.
func WithBudget(tokens int) CallOption {
	return func(s *callSettings) { s.budget = tokens }
}

// InvokeJSON runs a verb by name against the one action registry: JSON in,
// JSON out, the same wire shapes as the CLI and the HTTP surface (Article
// VI). verb must be one of the eight (Article X); in is marshalled to the
// verb's input, whose unknown fields are rejected with E_SCHEMA (Article
// VII, G-8). Every error is a *Error (FR-802).
func (c *Client) InvokeJSON(ctx context.Context, verb string, in any, opts ...CallOption) (json.RawMessage, error) {
	s := callSettings{}
	for _, opt := range opts {
		opt(&s)
	}
	b, err := json.Marshal(in)
	if err != nil {
		return nil, errs.Internal(err)
	}
	out, err := verbs.Registry().Invoke(&action.Call{Ctx: ctx, Budget: s.budget, Env: &verbs.Env{Repo: c.repo}}, verb, b)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}

// ErrorCode returns the code of err (FR-802): "" for nil, the named code of
// a *Error (E_STALE, E_SCHEMA, ...), E_INTERNAL for anything else.
func ErrorCode(err error) string { return errs.Code(err) }

// IsErrorCode reports whether err carries the given code.
func IsErrorCode(err error, code string) bool { return errs.Is(err, code) }
