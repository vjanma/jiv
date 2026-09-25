package viewer

// Page templates for the WS7.2 viewer. Chrome (headings, labels, notes)
// never restates a verdict — ledger text always renders inside a
// jiv-ledger-text span, which lintPage strips before checking FR-508.

import (
	"bytes"
	"html/template"

	"jiv.dev/jiv"
	"jiv.dev/jiv/internal/errs"
)

var funcs = template.FuncMap{
	"polref": func(p jiv.PolicyRef) string { return p.String() },
	// coveredPaths extracts the covered paths from a revocation scope map
	// without template gymnastics over untyped JSON.
	"coveredPaths": func(scope map[string]any) []string {
		if scope == nil {
			return nil
		}
		raw, _ := scope["covered"].([]any)
		out := make([]string, 0, len(raw))
		for _, v := range raw {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
		return out
	},
}

// layout is the shared document shell; each page supplies a
// <name>-content template that renderPage binds to "content".
const layoutSrc = `{{define "layout"}}<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · jiv viewer</title>
<link rel="stylesheet" href="/static/viewer.css">
</head>
<body class="jiv-viewer">
<div class="jiv-wrap">
<h1>{{.Title}}</h1>
<p class="jiv-meta">read-only page over the frozen ledger read contract · ledger text renders verbatim below, viewer chrome never restates it</p>
{{template "content" .}}
</div>
</body>
</html>{{end}}`

const partialSrc = `{{define "admissionSection"}}<section class="jiv-section jiv-admission">
<h2>Admission</h2>
<p class="jiv-verdict-line"><span class="jiv-decision jiv-decision-{{.Decision}}">{{.Decision}}</span> <span class="jiv-ledger-text" data-policy="{{polref .Policy}}">{{.Text}}</span></p>
<p class="jiv-kv"><span class="jiv-key">policy</span> <span class="jiv-policyref">{{polref .Policy}}</span> · mode {{.Mode}} · {{.Created}}</p>
{{- if .Produced}}
<p class="jiv-kv"><span class="jiv-key">produced</span> commit <span class="jiv-node-id">{{.Produced.Commit.Value}}</span> on <span class="jiv-node-id">{{.Produced.Ref}}</span> by {{.Produced.Mover}}</p>
{{- if .Unreachable}}
<p class="jiv-unreachable">admission commit <span class="jiv-node-id">{{.Produced.Commit.Value}}</span> — not reachable from the durable line {{.Produced.Ref}}</p>
{{- end}}{{- end}}
</section>{{end}}

{{define "warningsList"}}{{range .Ans.Out.Warnings}}<p class="jiv-warning"><span class="jiv-ledger-text">{{.}}</span></p>{{end}}{{end}}

{{define "claimSection"}}<section class="jiv-section jiv-claim">
<h2>Claim</h2>
<p class="jiv-kv"><span class="jiv-key">claim</span> <span class="jiv-node-id">{{.Ans.Out.Claim.Claim}}</span></p>
<p class="jiv-kv"><span class="jiv-key">state</span> {{.Ans.Out.Claim.State}} · producer {{.Ans.Out.Claim.Producer}} · principal {{.Ans.Out.Claim.Principal}}</p>
<p class="jiv-kv"><span class="jiv-key">host</span> {{.Ans.Out.Claim.Host}}</p>
<p class="jiv-kv"><span class="jiv-key">base tree</span> <span class="jiv-node-id">{{.Ans.Out.Claim.Base.Tree.Value}}</span></p>
<p class="jiv-kv"><span class="jiv-key">candidate</span> <span class="jiv-node-id">{{.Ans.Out.Claim.Candidate.Tree.Value}}</span></p>
{{- if .Ans.Out.Claim.ChangedPaths}}<p class="jiv-kv"><span class="jiv-key">changed paths</span> {{range .Ans.Out.Claim.ChangedPaths}}<span class="jiv-node-id">{{.}}</span> {{end}}</p>{{end}}
{{- if .Ans.Out.Claim.Supersedes}}<p class="jiv-kv"><span class="jiv-key">supersedes</span> <span class="jiv-node-id">{{.Ans.Out.Claim.Supersedes}}</span></p>{{end}}
<p class="jiv-kv"><span class="jiv-key">fulfills</span> {{.Ans.Out.Claim.Fulfills}} · {{.Ans.Out.Claim.Created}}</p>
{{template "coverageLine" $}}
{{template "rationaleList" $}}
</section>{{end}}

{{define "coverageLine"}}<p class="jiv-coverage-line"><span class="jiv-key">Coverage</span> <span class="jiv-ledger-text jiv-coverage-{{.Ans.Out.Claim.Coverage}}">{{.Ans.Out.Claim.Coverage}}</span>{{if eq .Ans.Out.Claim.Coverage "tree-only"}} — per-hunk authorship is not in the read surface (viewer contract §9.2){{end}}</p>{{end}}

{{define "rationaleList"}}{{if .Rationale}}<p class="jiv-note">Rationale — assertions by source (C-4), never composed by jiv:</p>
<ul class="jiv-list">
{{- range .Rationale}}
<li class="jiv-rationale-entry"><span class="jiv-ledger-text jiv-badge jiv-badge-assertion jiv-badge-{{.Src}}">{{.Text}}</span></li>
{{- end}}
</ul>{{end}}{{end}}

{{define "intentSection"}}<section class="jiv-section jiv-intent">
<h2>Intent</h2>
<p class="jiv-kv"><span class="jiv-key">goal</span> <span class="jiv-ledger-text">{{.Ans.Out.Intent.Goal}}</span></p>
{{- if .Ans.Out.Intent.Footprint}}<p class="jiv-kv"><span class="jiv-key">footprint</span> {{range .Ans.Out.Intent.Footprint}}<span class="jiv-node-id">{{.}}</span> {{end}}</p>{{end}}
{{- if .Ans.Out.Intent.External}}<p class="jiv-kv"><span class="jiv-key">external</span> {{range .Ans.Out.Intent.External}}<span class="jiv-node-id">{{.}}</span> {{end}}</p>{{end}}
<p class="jiv-kv"><span class="jiv-key">state</span> {{.Ans.Out.Intent.State}} · principal {{.Ans.Out.Intent.Principal}} · <span class="jiv-node-id">{{.Ans.Out.Intent.Intent}}</span></p>
</section>{{end}}

{{define "receiptList"}}<section class="jiv-section jiv-receipts">
<h2>Receipts</h2>
{{- if .Ans.Out.Receipts}}
<ul class="jiv-list">
{{- range .Ans.Out.Receipts}}
<li class="jiv-receipt">
<p class="jiv-kv"><span class="jiv-check">{{.Check}}@{{.Version}}</span> · verifier <span class="jiv-verifier">{{.Verifier}}</span></p>
<p class="jiv-kv">status: <span class="jiv-ledger-text">{{.Status}}</span></p>
<p class="jiv-kv">policy <span class="jiv-policyref">{{polref .Policy}}</span> · executions {{.Executions}}{{if .Reused}} · memoized receipt reused (D-22){{end}}</p>
<p class="jiv-kv jiv-subtle">receipt <span class="jiv-node-id">{{.Receipt}}</span> · issued {{.Issued}} · expires {{.Expires}}</p>
{{- if .Evidence}}<ul class="jiv-list">{{range .Evidence}}<li class="jiv-node-id">{{.}}</li>{{end}}</ul>{{end}}
</li>
{{- end}}
</ul>
{{- end}}
{{- if .Ans.Out.ReceiptsWy}}<p class="jiv-note">receipts: <span class="jiv-ledger-text">{{.Ans.Out.ReceiptsWy}}</span></p>{{end}}
</section>{{end}}

{{define "siblingsSection"}}<section class="jiv-section jiv-siblings">
<h2>Siblings</h2>
{{- if .Ans.Siblings}}
<ul class="jiv-list">
{{- range .Ans.Siblings}}
{{- if .Redacted}}
<li class="jiv-sibling jiv-locked">locked — redacted by per-node authorization (FR-703) · <span class="jiv-node-id">{{.ID}}</span></li>
{{- else}}
<li class="jiv-sibling"><span class="jiv-node-id">{{.ID}}</span> — <span class="jiv-ledger-text">{{.State}}</span></li>
{{- end}}
{{- end}}
</ul>
{{- end}}
{{- if .Ans.Out.SiblingsWy}}<p class="jiv-note">siblings: <span class="jiv-ledger-text">{{.Ans.Out.SiblingsWy}}</span></p>{{end}}
</section>{{end}}

{{define "revocationSection"}}<section class="jiv-section jiv-revocation">
<h2>Revocation</h2>
<p class="jiv-kv"><span class="jiv-key">reason</span> <span class="jiv-ledger-text">{{.Ans.Out.Revocation.Reason}}</span></p>
<p class="jiv-kv"><span class="jiv-key">via</span> {{.Ans.Out.Revocation.Via}} · <span class="jiv-node-id">{{.Ans.Out.Revocation.Revocation}}</span> · {{.Ans.Out.Revocation.Created}}</p>
{{- with .Ans.Out.Revocation.Scope}}<p class="jiv-kv"><span class="jiv-key">scope</span> covered: {{range coveredPaths .}}<span class="jiv-node-id">{{.}}</span> {{end}}</p>{{end}}
</section>{{end}}

{{define "noRecordSection"}}<section class="jiv-section jiv-norecord">
<p class="jiv-norecord-line">no jiv record</p>
{{- if .Ans.Out.Why}}<p><span class="jiv-ledger-text">{{.Ans.Out.Why}}</span></p>{{end}}
{{- if .Ans.Out.Resolved}}<p class="jiv-kv"><span class="jiv-key">resolved</span>{{if .Ans.Out.Resolved.Commit}} commit <span class="jiv-node-id">{{.Ans.Out.Resolved.Commit}}</span>{{end}}{{if .Ans.Out.Resolved.Trailer}} trailer <span class="jiv-node-id">{{.Ans.Out.Resolved.Trailer}}</span>{{end}}{{if .Ans.Out.Resolved.Claim}} claim <span class="jiv-node-id">{{.Ans.Out.Resolved.Claim}}</span>{{end}}</p>{{end}}
</section>{{end}}

{{define "chainStrip"}}{{if .Ans.Chain}}<section class="jiv-section jiv-chain">
<h2>Chain</h2>
<ol class="jiv-chain-list">
{{- range .Ans.Chain}}
{{- if .Redacted}}
<li class="jiv-node jiv-locked">locked — redacted by per-node authorization (FR-703) · <span class="jiv-node-id">{{.ID}}</span></li>
{{- else}}
<li class="jiv-node"><span class="jiv-node-id">{{.ID}}</span></li>
{{- end}}{{- end}}
</ol>
</section>{{end}}{{end}}

{{define "auditLine"}}{{if .Ans.Out.Audit}}<p class="jiv-audit jiv-note">audit entry: <span class="jiv-node-id">{{.Ans.Out.Audit}}</span></p>{{end}}{{end}}

{{define "steeringNote"}}{{if .Steer}}<p class="jiv-steering">budget steering — omitted: <span class="jiv-node-id">{{.Steer.OmittedList}}</span> · <span class="jiv-ledger-text">{{.Steer.How}}</span></p>{{end}}{{end}}`

const contentSrc = `{{define "claim-packet-content"}}
{{- if eq .Ans.Out.Record "none"}}
{{template "noRecordSection" .}}
{{- else}}
{{- if .Adm}}{{template "admissionSection" .Adm}}{{end}}
{{- if .Ans.Out.Claim}}{{template "claimSection" .}}{{end}}
{{- if .Ans.Out.Intent}}{{template "intentSection" .}}{{end}}
{{- if or .Ans.Out.Receipts .Ans.Out.ReceiptsWy}}{{template "receiptList" .}}{{end}}
{{- if or .Ans.Out.Siblings .Ans.Out.SiblingsWy}}{{template "siblingsSection" .}}{{end}}
{{- if .Ans.Out.Revocation}}{{template "revocationSection" .}}{{end}}
{{- end}}
{{template "warningsList" .}}
{{template "chainStrip" .}}
{{template "auditLine" .}}
{{template "steeringNote" .}}
{{end}}

{{define "verdict-content"}}
{{- if eq .Ans.Out.Record "none"}}
{{template "noRecordSection" .}}
{{- else}}
{{- if .Adm}}
{{template "admissionSection" .Adm}}
{{- else}}
<section class="jiv-section jiv-verdict-empty"><p>no admission recorded for this claim</p></section>
{{- end}}
{{- if .Ans.Out.Claim}}<p class="jiv-kv"><span class="jiv-key">claim</span> <span class="jiv-node-id">{{.Ans.Out.Claim.Claim}}</span> · state {{.Ans.Out.Claim.State}}</p>{{end}}
{{- end}}
{{template "warningsList" .}}
{{template "chainStrip" .}}
{{template "auditLine" .}}
{{template "steeringNote" .}}
{{end}}

{{define "trace-content"}}
{{- if eq .Ans.Out.Record "none"}}
{{template "noRecordSection" .}}
{{- else}}
{{- if .Ans.Out.Claim}}<section class="jiv-section jiv-trace">
<h2>Trace</h2>
{{template "coverageLine" $}}
{{template "rationaleList" $}}
</section>{{end}}
{{- if or .Ans.Out.Receipts .Ans.Out.ReceiptsWy}}{{template "receiptList" .}}{{end}}
<section class="jiv-section jiv-trace-note">
<p class="jiv-note">The frozen read surface returns no per-event action evidence (viewer contract §9.3); this timeline shows coverage, rationale assertions and receipt events only. The ledger records an allowlist of action evidence and nothing else by default (Article XII); anything it never recorded is never rendered here.</p>
</section>
{{- end}}
{{template "warningsList" .}}
{{template "chainStrip" .}}
{{template "auditLine" .}}
{{template "steeringNote" .}}
{{end}}

{{define "error-content"}}<section class="jiv-section jiv-error">
<p class="jiv-error-code">{{.Err.Code}}</p>
<p class="jiv-kv"><span class="jiv-key">message</span> {{.Err.Message}}</p>
{{- if .Err.WhatFailed}}<p class="jiv-kv"><span class="jiv-key">what_failed</span> <span class="jiv-node-id">{{.Err.WhatFailed}}</span></p>{{end}}
{{- if .Err.Why}}<p class="jiv-kv"><span class="jiv-key">why</span> {{.Err.Why}}</p>{{end}}
{{- if .Err.Example}}<p class="jiv-kv"><span class="jiv-key">example</span> <code>{{.Err.Example}}</code></p>{{end}}
{{- if .Err.Details}}<p class="jiv-kv"><span class="jiv-key">details</span> {{.Err.Details}}</p>{{end}}
</section>{{end}}

{{define "dag-content"}}
{{- if eq .Ans.Out.Record "none"}}
{{template "noRecordSection" .}}
{{- else}}
{{- if .Dag.Anchor.Intent}}
<section class="jiv-section jiv-dag-intent">
<h2>Intent</h2>
{{- if .Dag.Anchor.Intent.Redacted}}
<p class="jiv-locked-line jiv-locked">locked — redacted by per-node authorization (FR-703) · <span class="jiv-node-id">{{.Dag.Anchor.Intent.ID}}</span></p>
{{- else if .Dag.Anchor.Intent.Summary}}
<p class="jiv-kv"><span class="jiv-key">goal</span> <span class="jiv-ledger-text">{{.Dag.Anchor.Intent.Summary.Goal}}</span></p>
{{- if .Dag.Anchor.Intent.Summary.Footprint}}<p class="jiv-kv"><span class="jiv-key">footprint</span> {{range .Dag.Anchor.Intent.Summary.Footprint}}<span class="jiv-node-id">{{.}}</span> {{end}}</p>{{end}}
<p class="jiv-kv"><span class="jiv-key">state</span> {{.Dag.Anchor.Intent.Summary.State}} · principal {{.Dag.Anchor.Intent.Summary.Principal}} · <span class="jiv-node-id">{{.Dag.Anchor.Intent.ID}}</span></p>
{{- if .Dag.Anchor.Intent.Summary.Parent}}<p class="jiv-kv"><span class="jiv-key">parent intent</span> <span class="jiv-node-id">{{.Dag.Anchor.Intent.Summary.Parent}}</span></p>{{end}}
{{- end}}
</section>
{{- end}}
<section class="jiv-section jiv-dag">
<h2>Claims</h2>
<ul class="jiv-list jiv-dag-list">
{{- range .Dag.Cards}}
{{- if .Redacted}}
<li class="jiv-dag-card jiv-locked">locked — redacted by per-node authorization (FR-703) · <span class="jiv-node-id">{{.ID}}</span></li>
{{- else if .Err}}
<li class="jiv-dag-card jiv-dag-error"><span class="jiv-error-code">{{.Err.Code}}</span> {{.Err.Message}}{{if .Err.Why}} — <span class="jiv-ledger-text">{{.Err.Why}}</span>{{end}}</li>
{{- else}}
<li class="jiv-dag-card">
<p class="jiv-kv"><span class="jiv-node-id">{{.ID}}</span></p>
<p class="jiv-kv"><span class="jiv-key">state</span> <span class="jiv-state-{{.State}}"><span class="jiv-ledger-text">{{.State}}</span></span> · producer {{.Producer}} · coverage <span class="jiv-coverage-{{.Coverage}}"><span class="jiv-ledger-text">{{.Coverage}}</span></span> · {{.Created}}</p>
{{- if .Verdict}}<p class="jiv-verdict-line"><span class="jiv-decision jiv-decision-{{.Decision}}">{{.Decision}}</span> <span class="jiv-ledger-text" data-policy="{{.Policy}}">{{.Verdict}}</span></p>{{end}}
<p class="jiv-kv jiv-subtle">audit entry: <span class="jiv-node-id">{{.Audit}}</span></p>
</li>
{{- end}}
{{- end}}
</ul>
</section>
{{- end}}
{{template "warningsList" .}}
{{template "chainStrip" .}}
{{template "auditLine" .}}
{{template "steeringNote" .}}
{{end}}

{{define "diff-content"}}
{{- if .Diff}}
<section class="jiv-section jiv-diff">
<h2>Compared claims</h2>
<ul class="jiv-list jiv-diff-claims">
{{- range .Diff.Claims}}
<li class="jiv-diff-claim">
<p class="jiv-kv"><span class="jiv-node-id">{{.Claim}}</span> · producer {{.Producer}}</p>
<p class="jiv-kv"><span class="jiv-key">state</span> <span class="jiv-state-{{.State}}"><span class="jiv-ledger-text">{{.State}}</span></span></p>
</li>
{{- end}}
</ul>
</section>
{{- if .Diff.Rows}}
<section class="jiv-section jiv-diff-receipts">
<h2>Receipt states by check id</h2>
<table class="jiv-diff-table">
<thead><tr><th>check</th>{{range .Diff.Claims}}<th class="jiv-diff-col"><span class="jiv-mono">{{slice .Claim 7 19}}</span></th>{{end}}</tr></thead>
<tbody>
{{- range .Diff.Rows}}
<tr><td class="jiv-check">{{.Check}}</td>{{range .Cells}}{{if .}}<td><span class="jiv-ledger-text">{{.}}</span></td>{{else}}<td class="jiv-diff-nocell">—</td>{{end}}{{end}}</tr>
{{- end}}
</tbody>
</table>
</section>
{{- end}}
{{- range .Diff.Claims}}
<section class="jiv-section jiv-diff-side">
<h2 class="jiv-node-id">{{.Claim}}</h2>
{{- if .Paths}}<p class="jiv-kv"><span class="jiv-key">changed paths</span> {{range .Paths}}<span class="jiv-node-id">{{.}}</span> {{end}}</p>{{end}}
{{- if .Entities}}<p class="jiv-kv"><span class="jiv-key">entities</span></p>
<ul class="jiv-list">{{range .Entities}}<li class="jiv-node-id">{{.Path}}:{{.Start}}-{{.End}} <span class="jiv-diff-add">+{{.Added}}</span> <span class="jiv-diff-del">-{{.Removed}}</span></li>{{end}}</ul>{{end}}
{{- if .EntitiesNote}}<p class="jiv-note">entities: <span class="jiv-ledger-text">{{.EntitiesNote}}</span></p>{{end}}
{{- if .EntitiesEmptyBecause}}<p class="jiv-note">entities: <span class="jiv-ledger-text">{{.EntitiesEmptyBecause}}</span></p>{{end}}
{{- if .Cost}}<p class="jiv-kv"><span class="jiv-key">cost</span> {{.Cost}} <span class="jiv-subtle">— sum of the aligned receipts' tier costs, as reported</span></p>{{end}}
{{- if .Rationale}}<p class="jiv-note">Rationale — assertions by source (C-4), never composed by jiv:</p>
<ul class="jiv-list">{{range .Rationale}}<li class="jiv-rationale-entry"><span class="jiv-badge jiv-badge-{{.Source}}">{{.Source}} {{.Kind}} · <span class="jiv-ledger-text">{{.Blob.Kind}}:{{.Blob.Value}}</span></span></li>{{end}}</ul>{{end}}
{{- if .ReceiptsByCheckEmptyBecause}}<p class="jiv-note">receipts: <span class="jiv-ledger-text">{{.ReceiptsByCheckEmptyBecause}}</span></p>{{end}}
{{- if .RationaleEmptyBecause}}<p class="jiv-note">rationale: <span class="jiv-ledger-text">{{.RationaleEmptyBecause}}</span></p>{{end}}
</section>
{{- end}}
{{- end}}
{{template "steeringNote" .}}
{{end}}`

var tmplSet = template.Must(template.New("layout").Funcs(funcs).Parse(layoutSrc + partialSrc + contentSrc))

func execute(page string, data *pageData, buf *bytes.Buffer) error {
	t, err := tmplSet.Clone()
	if err != nil {
		return err
	}
	content := t.Lookup(page + "-content")
	if content == nil {
		return errs.New("E_SCHEMA", "no content template for page", page, "", "")
	}
	if _, err := t.AddParseTree("content", content.Tree); err != nil {
		return err
	}
	return t.ExecuteTemplate(buf, "layout", data)
}
