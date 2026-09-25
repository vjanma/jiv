package viewer

// The read client is the viewer's only path to a read response (contract
// §10): POST {base}/v0/why with a bearer token and the budget query
// parameter. Until WS6 ships the HTTP server, point it at the fixture
// double.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"jiv.dev/jiv"
)

// ReadClient reads /v0/why and /v0/compare over HTTP.
type ReadClient struct {
	BaseURL string
	Token   string
	Budget  int
	HTTP    *http.Client
}

// ReadError is a failed read: the registry's teaching-error shape, typed so
// callers cannot miss the fields (FR-802). The field is named Err because an
// embedded jiv.Error's field name would mask the promoted Error() method.
type ReadError struct{ Err jiv.Error }

func (e *ReadError) Error() string { return e.Err.Error() }

// Why queries the read endpoint for a target (path:line, commit, or claim
// id). A non-2xx response decodes into a typed ReadError; anything else
// decodes as a WhyAnswer.
func (c *ReadClient) Why(ctx context.Context, target string) (WhyAnswer, error) {
	if c.HTTP == nil {
		c.HTTP = http.DefaultClient
	}
	body, err := json.Marshal(jiv.WhyInput{Target: target})
	if err != nil {
		return WhyAnswer{}, err
	}
	u := c.BaseURL + "/v0/why?budget=" + strconv.Itoa(c.Budget)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return WhyAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return WhyAnswer{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return WhyAnswer{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e jiv.Error
		if jerr := json.Unmarshal(raw, &e); jerr != nil || e.Code == "" {
			return WhyAnswer{}, &ReadError{Err: jiv.Error{
				Code:       "E_SCHEMA",
				Message:    "read endpoint returned a non-error body with a failure status",
				WhatFailed: u,
				Why:        fmt.Sprintf("status %d", resp.StatusCode),
			}}
		}
		return WhyAnswer{}, &ReadError{Err: e}
	}
	return DecodeWhy(raw)
}

// Compare aligns two or more claim ids through the read API (FR-704). A
// non-2xx response decodes into a typed ReadError; anything else decodes as
// a CompareAnswer.
func (c *ReadClient) Compare(ctx context.Context, claims []string) (CompareAnswer, error) {
	if c.HTTP == nil {
		c.HTTP = http.DefaultClient
	}
	body, err := json.Marshal(jiv.CompareInput{Claims: claims})
	if err != nil {
		return CompareAnswer{}, err
	}
	u := c.BaseURL + "/v0/compare?budget=" + strconv.Itoa(c.Budget)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return CompareAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return CompareAnswer{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return CompareAnswer{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e jiv.Error
		if jerr := json.Unmarshal(raw, &e); jerr != nil || e.Code == "" {
			return CompareAnswer{}, &ReadError{Err: jiv.Error{
				Code:       "E_SCHEMA",
				Message:    "read endpoint returned a non-error body with a failure status",
				WhatFailed: u,
				Why:        fmt.Sprintf("status %d", resp.StatusCode),
			}}
		}
		return CompareAnswer{}, &ReadError{Err: e}
	}
	return DecodeCompare(raw)
}
