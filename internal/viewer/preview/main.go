// Command preview serves the WS7.2/WS7.3 viewer pages against fixture data.
//
// This is the dogfooding harness for screenshots and manual review — not the
// deployment decision (WS7.4 decides between `jiv serve` and a static host).
// Pages render through the same DecodeWhy, ComposeDAG and page functions the
// tests exercise, with the fixture double standing in for the WS6 read API
// (viewer contract §1).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/http/httptest"

	"jiv.dev/jiv/internal/viewer"
)

type route struct {
	fixture string
	page    string // packet | verdict | trace | error | dag | diff
	target  string
}

var routes = map[string]route{
	"/packet":       {"why-claim-packet", "packet", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/verdict":      {"why-claim-packet", "verdict", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/trace":        {"why-claim-packet", "trace", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/tree-only":    {"why-tree-only", "trace", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/no-record":    {"why-no-record", "packet", "9a8b7c6d9a8b7c6d9a8b7c6d9a8b7c6d9a8b7c6d"},
	"/redacted":     {"why-redacted", "packet", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/force-pushed": {"why-force-pushed", "verdict", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/revoked":      {"why-revoked", "packet", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/steered":      {"why-steered", "packet", "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"},
	"/not-found":    {"error-e-not-found", "error", "sha256:deaddeaddeaddeaddeaddeaddeaddeaddeaddeaddeaddeaddeaddeaddeaddead"},
	// WS7.3 routes: the DAG composes why calls through the manifest double;
	// the diff reads the compare fixture (the same one the tests pin).
	"/dag":        {"", "dag", anchorID},
	"/dag-locked": {"", "dag-locked", anchorID},
	"/diff":       {"compare-siblings", "diff", ""},
}

// manifest wires the DAG page's composed reads: the anchor target and its
// The graph node ids the fixture doubles carry.
const (
	anchorID       = "sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1"
	lostSiblingID  = "sha256:5105510551055105510551055105510551055105510551055105510551055105"
	staleSiblingID = "sha256:57a157a157a157a157a157a157a157a157a157a157a157a157a157a157a157a1"
)

// dagManifest wires the DAG page's composed reads: the anchor target and
// its sibling ids, as the fixtures list them.
var dagManifest = map[string]string{
	anchorID:       "why-claim-packet",
	lostSiblingID:  "why-dag-sibling-lost",
	staleSiblingID: "why-dag-sibling-stale",
}

// dagLockedManifest composes the same graph from the anchor-locked fixture:
// the redacted sibling stub it carries is preserved without a follow-up
// read and renders as a locked node (FR-703).
var dagLockedManifest = map[string]string{
	anchorID:      "why-dag-anchor-locked",
	lostSiblingID: "why-dag-sibling-lost",
}

// fixtureServer pins one fixture name onto the double so a ReadClient
// pointed at it always reads that fixture.
func fixtureServer(name string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		q.Set("fixture", name)
		r.URL.RawQuery = q.Encode()
		viewer.DoubleHandler().ServeHTTP(w, r)
	}))
}

// manifestServer routes why calls by target through the manifest (a target
// outside it answers the registry's E_NOT_FOUND teaching error) and compare
// calls through the named compare fixture.
func manifestServer(why map[string]string, compare string) *httptest.Server {
	return httptest.NewServer(viewer.ManifestHandler(why, compare))
}

func render(w http.ResponseWriter, c *viewer.ReadClient, rt route) {
	var page []byte
	var err error
	switch rt.page {
	case "error":
		_, readErr := c.Why(context.Background(), rt.target)
		var re *viewer.ReadError
		if !errors.As(readErr, &re) {
			http.Error(w, fmt.Sprintf("expected a typed read error, got %v", readErr), http.StatusInternalServerError)
			return
		}
		page, err = viewer.ErrorPage(&re.Err)
	case "dag", "dag-locked":
		var view viewer.DAGView
		view, err = viewer.ComposeDAG(context.Background(), c, rt.target)
		if err == nil {
			page, err = viewer.DAG(view)
		}
	case "diff":
		var ans viewer.CompareAnswer
		ans, err = c.Compare(context.Background(), []string{
			"sha256:c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1c1a1",
			"sha256:5105510551055105510551055105510551055105510551055105510551055105",
			"sha256:57a157a157a157a157a157a157a157a157a157a157a157a157a157a157a157a157a1",
		})
		if err == nil {
			page, err = viewer.Diff(ans)
		}
	default:
		var ans viewer.WhyAnswer
		ans, err = c.Why(context.Background(), rt.target)
		if err == nil {
			switch rt.page {
			case "packet":
				page, err = viewer.ClaimPacket(ans)
			case "verdict":
				page, err = viewer.Verdict(ans)
			case "trace":
				page, err = viewer.Trace(ans)
			}
		}
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

const indexSrc = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>jiv viewer preview</title>
<link rel="stylesheet" href="/static/viewer.css"></head>
<body class="jiv-viewer"><div class="jiv-wrap">
<h1>jiv viewer · fixture preview</h1>
<p class="jiv-meta">WS7.2/WS7.3 pages against hand-authored fixtures; the WS6 read API replaces the double when it lands.</p>
<ul class="jiv-index">
<li><a href="/packet">Claim packet — full chain, receipts with FR-408 overlay, siblings</a></li>
<li><a href="/verdict">Verdict — admitted under policy default@0</a></li>
<li><a href="/trace">Trace — events coverage, C-4 rationale, receipt events</a></li>
<li><a href="/dag">DAG — intent, claims and siblings composed from why calls</a></li>
<li><a href="/dag-locked">DAG — locked positions: a redacted sibling renders as a locked node (FR-703)</a></li>
<li><a href="/diff">Sibling diff — receipt states, paths, cost, rationale (FR-704)</a></li>
<li><a href="/tree-only">Trace — tree-only coverage, honest gap (§9.2)</a></li>
<li><a href="/no-record">No record — FR-702 honest absence</a></li>
<li><a href="/redacted">Redacted — locked chain node (FR-703)</a></li>
<li><a href="/force-pushed">Force-push — admission commit unreachable (§7.2)</a></li>
<li><a href="/revoked">Revocation — scope report</a></li>
<li><a href="/steered">Budget steering — verbatim how-message</a></li>
<li><a href="/not-found">Error — E_NOT_FOUND teaching fields</a></li>
</ul>
</div></body></html>`

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	flag.Parse()

	clients := map[string]*viewer.ReadClient{}
	servers := []*httptest.Server{}
	defer func() {
		for _, srv := range servers {
			srv.Close()
		}
	}()
	for path, rt := range routes {
		var srv *httptest.Server
		switch rt.page {
		case "dag":
			srv = manifestServer(dagManifest, "")
		case "dag-locked":
			srv = manifestServer(dagLockedManifest, "")
		case "diff":
			srv = manifestServer(map[string]string{}, "compare-siblings")
		default:
			srv = fixtureServer(rt.fixture)
		}
		servers = append(servers, srv)
		clients[path] = &viewer.ReadClient{BaseURL: srv.URL, Token: "preview-local-only", Budget: 100000, HTTP: srv.Client()}
	}

	mux := http.NewServeMux()
	mux.Handle("/static/", viewer.Static())
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			rt, ok := routes[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			render(w, clients[r.URL.Path], rt)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		t := template.Must(template.New("index").Parse(indexSrc))
		if err := t.Execute(w, nil); err != nil {
			log.Print(err)
		}
	})

	log.Printf("viewer preview listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
