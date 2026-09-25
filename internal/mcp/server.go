// WS5.3 — MCP stdio transport (T-60, FR-804).
//
// Wire behavior follows the MCP 2025-06-18 specification over stdio: one
// JSON-RPC 2.0 message per line; initialize negotiates a protocol version
// (the server echoes a version it supports — its latest when the client
// requests an unknown one); notifications produce no response; unknown
// methods are -32601; malformed lines are -32700.
//
// Tool-call error mapping (D-33): an unknown tool is the MCP spec's
// invalid-params protocol error (-32602) and carries the registry's
// five-field teaching error (FR-802) in `error.data`; a verb that ran and
// failed is a successful protocol message whose result is `isError: true`
// with the same five-field error JSON as its text content — exactly the
// object the CLI prints, so agents parse one error shape everywhere
// (Article VI parity).
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"jiv.dev/jiv/internal/action"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/verbs"
)

// latestProtocolVersion is what the server answers when a client requests
// a version this build does not support (MCP lifecycle: respond with a
// version the server supports; SHOULD be its latest).
const latestProtocolVersion = "2025-06-18"

// supportedProtocolVersions are the released MCP revisions whose tool and
// lifecycle shapes this server implements. A version is advertised only
// after its shapes are honored (the tests assert each one).
var supportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// Handler answers MCP requests against one registry and one repository
// directory (the directory the CLI process runs in — `jiv mcp` serves the
// repository at ".").
type Handler struct {
	reg *action.Registry
	dir string
}

// NewHandler builds a handler serving reg over the jiv repository at dir.
func NewHandler(reg *action.Registry, dir string) *Handler {
	return &Handler{reg: reg, dir: dir}
}

// rpcRequest is the incoming JSON-RPC 2.0 message. A missing or null id
// makes the message a notification, which never gets a response.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// rpcResponse is the outgoing result-or-error envelope. Error.data holds
// the FR-802 teaching error when one applies.
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError is the JSON-RPC error object; Data carries a marshaled
// errs.Error (the FR-802 five fields) when the failure teaches.
type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Handle processes one JSON-RPC message and returns the response bytes, or
// nil for notifications and blank lines (MCP: notifications are silent).
// Tool execution runs against context.Background() — the stdio loop owns
// cancellation, and a v0 local ledger is single-writer (D-19).
func (h *Handler) Handle(line []byte) []byte {
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "" {
		return nil
	}
	var req rpcRequest
	if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
		return marshalResponse(&rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "Parse error: request is not valid JSON"},
		})
	}
	notification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.Method == "" {
		if notification {
			return nil
		}
		return marshalResponse(errorResponse(req.ID, -32600, "Invalid Request: message has no method"))
	}
	if notification {
		return nil // notifications/initialized, notifications/cancelled, and any future notification
	}
	if req.JSONRPC != "2.0" {
		return marshalResponse(errorResponse(req.ID, -32600, "Invalid Request: jsonrpc must be exactly \"2.0\""))
	}

	switch req.Method {
	case "initialize":
		return h.initialize(req)
	case "ping":
		return marshalResponse(&rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: json.RawMessage(`{}`)})
	case "tools/list":
		return marshalResponse(&rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: toolsListResult(h.reg)})
	case "tools/call":
		return h.toolsCall(req)
	default:
		return marshalResponse(errorResponse(req.ID, -32601, "Method not found: "+req.Method))
	}
}

// initialize answers the lifecycle handshake, echoing the requested
// protocol version when this build supports it, else its latest.
func (h *Handler) initialize(req rpcRequest) []byte {
	var params struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(req.Params, &params) // absent params negotiate to the latest
	negotiated := latestProtocolVersion
	for _, v := range supportedProtocolVersions {
		if params.ProtocolVersion == v {
			negotiated = v
			break
		}
	}
	result, _ := json.Marshal(map[string]any{
		"protocolVersion": negotiated,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo": map[string]any{
			"name":    "jiv",
			"title":   "jiv — claim ledger and admission gate",
			"version": "v0",
		},
		"instructions": "jiv exposes its eight verbs as tools. Every tool returns the same JSON as the jiv CLI " +
			"(Article VI parity), and every failure carries code, message, what_failed, why, and example (FR-802).",
	})
	return marshalResponse(&rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result})
}

// toolsCall runs one verb through the registry — the same Invoke path the
// CLI uses, so MCP adds no semantics of its own (Article VI).
func (h *Handler) toolsCall(req rpcRequest) []byte {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return marshalResponse(errorResponse(req.ID, -32602, "Invalid params: "+err.Error()))
	}
	if !action.IsVerb(params.Name) {
		// Unknown tool: the MCP spec's invalid-params protocol error, with
		// the registry's own teaching error as data (D-33) — the same
		// E_UNKNOWN_VERB the CLI would print (FR-802; Article VI parity).
		data, _ := json.Marshal(action.UnknownVerbError(params.Name))
		return marshalResponse(&rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{
			Code:    -32602,
			Message: "Unknown tool: " + params.Name,
			Data:    data,
		}})
	}

	r, err := repo.Open(h.dir)
	if err != nil {
		return toolError(req.ID, asTeachingError(err))
	}
	defer r.Close()

	out, err := h.reg.Invoke(&action.Call{Ctx: context.Background(), Env: &verbs.Env{Repo: r}}, params.Name, params.Arguments)
	if err != nil {
		return toolError(req.ID, asTeachingError(err))
	}
	result, _ := json.Marshal(map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(out)}},
		"isError": false,
	})
	return marshalResponse(&rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result})
}

// toolError reports a verb failure as a tool result the calling agent can
// read: isError true, text = the five-field error JSON the CLI prints
// (FR-802). The protocol message itself succeeds — the tool ran and
// reported a refusal.
func toolError(id json.RawMessage, e *errs.Error) []byte {
	result, _ := json.Marshal(map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(e.JSON())}},
		"isError": true,
	})
	return marshalResponse(&rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
}

// asTeachingError keeps every failure teaching: errors from repo.Open and
// the registry are already errs.Error; anything else is wrapped, never
// swallowed (Article IX discipline).
func asTeachingError(err error) *errs.Error {
	var e *errs.Error
	if errors.As(err, &e) {
		return e
	}
	return errs.Internal(err)
}

func errorResponse(id json.RawMessage, code int, message string) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message}}
}

func marshalResponse(r *rpcResponse) []byte {
	b, err := json.Marshal(r)
	if err != nil {
		panic("mcp: response must always marshal: " + err.Error())
	}
	return b
}

// Serve runs the stdio loop: one JSON-RPC message per line on in, one
// response line per request on out. Notifications produce no line. The
// loop ends when in is exhausted (the client closed stdin — the MCP
// shutdown handshake) or ctx is cancelled. Serve serves the repository in
// the process working directory, the same "." rule as every other jiv
// command.
func Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	h := NewHandler(verbs.Registry(), ".")
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024) // tool arguments may be large
	w := bufio.NewWriter(out)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if resp := h.Handle(scanner.Bytes()); resp != nil {
			if _, err := w.Write(resp); err != nil {
				return err
			}
			if err := w.WriteByte('\n'); err != nil {
				return err
			}
			if err := w.Flush(); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}
