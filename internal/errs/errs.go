// Package errs defines the one error shape every jiv surface emits
// (FR-802, Article VI): code, message, what_failed, why, example.
package errs

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Error is a named, teaching error. Every field is user-visible.
type Error struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	WhatFailed string `json:"what_failed"`
	Why        string `json:"why"`
	Example    string `json:"example"`
	Details    any    `json:"details,omitempty"`
}

func (e *Error) Error() string {
	if e.WhatFailed != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.WhatFailed)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// New builds an error with the five required fields.
func New(code, message, whatFailed, why, example string) *Error {
	return &Error{Code: code, Message: message, WhatFailed: whatFailed, Why: why, Example: example}
}

// Newf is New with a formatted what_failed.
func Newf(code, message, why, example, whatFailedFmt string, args ...any) *Error {
	return New(code, message, fmt.Sprintf(whatFailedFmt, args...), why, example)
}

// With attaches details and returns the error for chaining.
func (e *Error) With(details any) *Error {
	e.Details = details
	return e
}

// Code returns the code of err if it is an *Error, or E_INTERNAL otherwise;
// "" for nil.
func Code(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "E_INTERNAL"
}

// Is reports whether err carries the given code.
func Is(err error, code string) bool { return Code(err) == code }

// Wrap converts any error into an *Error with the given code, preserving an
// existing *Error untouched.
func Wrap(err error, code, message, example string) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Code: code, Message: message, WhatFailed: err.Error(), Why: "an underlying operation failed; the text above is its own report", Example: example}
}

// JSON renders the error object.
func (e *Error) JSON() []byte {
	b, _ := json.Marshal(e)
	return b
}

// Internal is the fallback for unexpected failures.
func Internal(err error) *Error {
	return Wrap(err, "E_INTERNAL", "an internal error occurred", "rerun with JIV_DEBUG=1 for a stack trace")
}
