// Allowlist enforcement at the boundary (Article XII): vendor event lines
// project onto the host.Event shape and nothing else, and fetched objects
// must hash back to the oid they were fetched under.
package codexcloud

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/host"
)

// projectEvents decodes vendor NDJSON onto the allowlisted host.Event
// shape (tool identity, timing, action, exit state, links — nothing else).
// argv, stdout-like payloads and reasoning are dropped here, at the
// boundary; they never reach evidence storage. Required identity fields
// (seq, at, tool, action) must be present: a stream that omits tool
// identity is a protocol violation, not a best-effort projection.
func projectEvents(ndjson []byte) ([]host.Event, error) {
	var out []host.Event
	for i, line := range strings.Split(string(ndjson), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		ev, err := allowlistEvent([]byte(line))
		if err != nil {
			return nil, fmt.Errorf("event %d: %w", i+1, err)
		}
		out = append(out, ev)
	}
	return out, nil
}

func allowlistEvent(line []byte) (host.Event, error) {
	var raw struct {
		Seq         *float64 `json:"seq"`
		At          *string  `json:"at"`
		Tool        *string  `json:"tool"`
		ToolVersion string   `json:"tool_version"`
		Action      *string  `json:"action"`
		Exit        any      `json:"exit"`
		Links       []struct {
			Kind   string        `json:"kind"`
			Digest digest.Digest `json:"digest"`
		} `json:"links"`
	}
	if err := json.Unmarshal(line, &raw); err != nil {
		return host.Event{}, errs.New("E_HOST_UNREACHABLE", "event line is not valid JSON", "", err.Error(), "")
	}
	if raw.Seq == nil || raw.At == nil || raw.Tool == nil || raw.Action == nil {
		return host.Event{}, errs.New("E_HOST_UNREACHABLE", "event lacks required allowlisted identity fields (seq, at, tool, action)",
			string(line), "", "")
	}
	ev := host.Event{
		Seq:         int(*raw.Seq),
		At:          *raw.At,
		Tool:        *raw.Tool,
		ToolVersion: raw.ToolVersion,
		Action:      *raw.Action,
		Exit:        raw.Exit,
	}
	for _, l := range raw.Links {
		if l.Kind == "" || l.Digest.IsZero() {
			return host.Event{}, errs.New("E_HOST_UNREACHABLE", "event link is malformed", string(line), "", "")
		}
		if err := l.Digest.Validate(); err != nil {
			return host.Event{}, errs.New("E_HOST_UNREACHABLE", "event link digest is malformed", string(line), err.Error(), "")
		}
		ev.Links = append(ev.Links, host.Link{Kind: l.Kind, Digest: l.Digest})
	}
	return ev, nil
}

// hashBack verifies raw git object bytes against the oid they were fetched
// under: the content store is content-addressed, so this check is the whole
// of digest re-verification. A mismatch is E_TREE_MISMATCH before anything
// can reach a claim.
func hashBack(oid string, b []byte) error {
	sum := sha1.Sum(b)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), oid) {
		return errs.New("E_TREE_MISMATCH", "fetched object does not hash to the digest it was fetched under", oid, "", "")
	}
	return nil
}

// objectType reads the "<type> <size>" header of raw git object bytes.
func objectType(b []byte) (string, error) {
	nul := bytes.IndexByte(b, 0)
	if nul < 0 {
		return "", errs.New("E_TREE_MISMATCH", "object is not a raw git object", "", "", "")
	}
	typ, _, ok := strings.Cut(string(b[:nul]), " ")
	if !ok {
		return "", errs.New("E_TREE_MISMATCH", "object header is malformed", "", "", "")
	}
	return typ, nil
}

// treeEntry is one entry of a raw tree object.
type treeEntry struct {
	Mode string
	Name string
	Oid  string
}

// treeEntryList splits a raw tree object into its entries. Submodule
// entries (mode 160000, gitlink) get an empty oid: the vendor object store
// holds no commit for them.
func treeEntryList(b []byte) ([]treeEntry, error) {
	var out []treeEntry
	for i := 0; i < len(b); {
		nul := bytes.IndexByte(b[i:], 0)
		if nul < 0 {
			return nil, errs.New("E_TREE_MISMATCH", "tree entry is truncated", "", "", "")
		}
		header := string(b[i : i+nul])
		mode, name, ok := strings.Cut(header, " ")
		if !ok || mode == "" || name == "" {
			return nil, errs.New("E_TREE_MISMATCH", "tree entry header is malformed", header, "", "")
		}
		oidStart := i + nul + 1
		if oidStart+20 > len(b) {
			return nil, errs.New("E_TREE_MISMATCH", "tree entry oid is truncated", header, "", "")
		}
		entry := treeEntry{Mode: mode, Name: name, Oid: hex.EncodeToString(b[oidStart : oidStart+20])}
		if entry.Mode == "160000" {
			entry.Oid = "" // gitlink: no object to fetch
		}
		out = append(out, entry)
		i = oidStart + 20
	}
	return out, nil
}

// commitTreeOid reads the root tree oid from a raw commit object (the first
// line is "tree <40 hex>").
func commitTreeOid(b []byte) (string, error) {
	first := b
	if nul := bytes.IndexByte(b, 0); nul >= 0 {
		first = b[:nul]
	}
	for _, line := range strings.Split(string(first), "\n") {
		if _, rest, ok := strings.Cut(line, "tree "); ok {
			return strings.TrimSpace(rest), nil
		}
	}
	return "", errs.New("E_TREE_MISMATCH", "commit object carries no tree line", "", "", "")
}
