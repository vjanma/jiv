package jiv

import (
	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/repo"
	"jiv.dev/jiv/internal/verbs"
)

// The surface's types are aliases of the core's In/Out shapes: the SDK, the
// CLI and the HTTP API share one wire format and cannot drift (Article VI).
// Every alias here is part of the stable surface; the aliased internal
// definitions are not.

// InitOptions bootstrap a repository. Principal names the identity this
// process runs as (defaults to git's user.email); Policy overrides the
// policy ref; KeyStore sets the signing key directory.
type InitOptions = repo.InitOptions

// InitResult is the init report: root, ledger, principal, durable_ref,
// created (paths made this call) and policy.
type InitResult = map[string]any

// Digest is a {kind, value} pair (Article VIII): never assume sha1 or git —
// kinds include sha256 and git-commit-sha1/sha256 (D-20).
type Digest = digest.Digest

// Error is jiv's one error shape (FR-802): a named, teaching error whose
// five fields — code, message, what_failed, why, example — are the JSON
// every jiv surface emits for a failure.
type Error = errs.Error

// ---- intend (FR-101..106) ----

// IntendInput is the input of [Client.Intend]: goal, footprint, optional
// parent intent, and the lease actions Renew, Release, Break (D-26).
type IntendInput = verbs.IntendIn

// IntendOutput is the registered intent plus [Advice]: overlaps, history on
// these paths, the facing policy tier, and required leases.
type IntendOutput = verbs.IntendOut

// Advice is what intend tells the caller before work starts (FR-102,
// FR-106): overlapping open intents, lost or revoked claims on the
// footprint, the policy tier the paths face, and leases the policy requires.
type Advice = verbs.Advice

// OverlapOut is one overlapping open intent (FR-102).
type OverlapOut = verbs.OverlapOut

// HistoryOut is one lost or revoked claim on the footprint (FR-102).
type HistoryOut = verbs.HistoryOut

// LeaseNeed is one lease the policy requires before work starts (FR-103).
type LeaseNeed = verbs.LeaseNeed

// LeaseOut is the state of one intent lease after a renew, release or break
// (D-26).
type LeaseOut = verbs.LeaseOut

// ---- adopt (FR-201..206) ----

// AdoptInput is the input of [Client.Adopt]: the worktree Locator, the
// intent, optional resumption of a lost claim's tree (FR-205, not in this
// build) and a parent attempt for nested producers (FR-206).
type AdoptInput = verbs.AdoptIn

// AdoptOutput is the adopted attempt: its id, the base tree, the coverage of
// the host's events (FR-204) and the model that will produce the change.
type AdoptOutput = verbs.AdoptOut

// ModelAsserted is the producer identity an adopt asserts.
type ModelAsserted = verbs.ModelAsserted

// TreeRefOut is a content-store tree ref with its digest and TTL.
type TreeRefOut = verbs.TreeRefOut

// ---- claim (FR-301..306, FR-104) ----

// ClaimInput is the input of [Client.Claim]: the attempt, optional
// Fulfills (claiming the intent complete), Supersedes, and Stamp to write
// the Jiv-Claim trailer commit (Article I).
type ClaimInput = verbs.ClaimIn

// ClaimOutput is the claim: its id, changed paths, authorship, the trailer
// commit when stamped, and sibling claims.
type ClaimOutput = verbs.ClaimOut

// ---- verify (FR-401..406) ----

// VerifyInput is the input of [Client.Verify]: claim ids, an optional
// policy ref, Wait for synchronous runs, and the Retry rule (FR-405).
type VerifyInput = verbs.VerifyIn

// VerifyOutput answers per claim.
type VerifyOutput = verbs.VerifyOut

// ClaimVerification is one claim's verification: receipt states, coverage
// gaps, and the aggregate state (FR-401..404).
type ClaimVerification = verbs.ClaimVerification

// ReceiptOut is one receipt: which check ran, its state, memo key and
// executions (D-22, FR-405), signed by the verifier (FR-406).
type ReceiptOut = verbs.ReceiptOut

// GapOut is one coverage gap: paths the host's events did not cover (FR-204).
type GapOut = verbs.GapOut

// ---- compare (FR-704) ----

// CompareInput is the input of [Client.Compare]: two or more claims to
// align. Real since T-51 (FR-704); fewer than two claims is E_SCHEMA.
type CompareInput = verbs.CompareIn

// CompareOutput is the aligned comparison (FR-704).
type CompareOutput = verbs.CompareOut

// CompareClaimOut is one claim's side of [CompareOutput]: paths, entities,
// receipt states by check id, cost and rationale. Part of the frozen
// CompareOut surface — SDK consumers decode the element type too.
type CompareClaimOut = verbs.CompareClaimOut

// EntityOut is one line-level entity: a changed line range in the candidate
// tree, as the tree diff reports it.
type EntityOut = verbs.EntityOut

// RationaleOut is one rationale entry exactly as the claim records it (C-4):
// kind carries the assertion label, source names who supplied it, blob
// points at the producer's own bytes.
type RationaleOut = verbs.RationaleOut

// BlobRef is a digest pointer into the content-addressed blob space.
type BlobRef = verbs.BlobRef

// ---- admit (FR-503..508) ----

// AdmitInput is the input of [Client.Admit]: the claim, the mode (local in
// v0), and an optional policy ref.
type AdmitInput = verbs.AdmitIn

// AdmitOutput is the decision: decision, unmet rules on deny, the human
// route on pending (FR-503), the policy ref, and what git moved (FR-507).
type AdmitOutput = verbs.AdmitOut

// RouteOut is the human path a pending admission names (FR-503).
type RouteOut = verbs.RouteOut

// ProducedOut records what a decision produced: the admission node and the
// durable ref move.
type ProducedOut = verbs.ProducedOut

// IntentState is what the admitted claim does to its intent: remains open
// or is marked fulfilled (FR-104).
type IntentState = verbs.IntentState

// SiblingOut is one sibling claim marked lost by this admission (FR-507).
type SiblingOut = verbs.SiblingOut

// ---- revoke (FR-601..603) ----

// RevokeInput is the input of [Client.Revoke]: the claim to reverse and the
// reason. The verb is a stub in this build (E_NOT_IMPLEMENTED, T-52).
type RevokeInput = verbs.RevokeIn

// RevokeOutput is the revocation report with its honest scope: covered,
// excluded, unknown_external_effects. The verb is a stub in this build.
type RevokeOutput = verbs.RevokeOut

// ---- why (FR-701..703) ----

// WhyInput is the input of [Client.Why]: a Target of the form path:line,
// commit, or claim id.
type WhyInput = verbs.WhyIn

// WhyOutput is the answer: the record kind, the resolved chain, the claim
// packet, the admission (FR-701) and the audit entry the query wrote
// (FR-703).
type WhyOutput = verbs.WhyOut

// ResolvedOut is the resolved chain segment for one target form.
type ResolvedOut = verbs.ResolvedOut

// AdmissionOut is the admission recorded for the claim: decision, policy
// ref, receipts, merge commit and ref mover (FR-506).
type AdmissionOut = verbs.AdmissionOut

// ClaimSummary is the claim packet: producer, authorship, changed paths and
// state.
type ClaimSummary = verbs.ClaimSummary

// IntentSummary is the intent above the claim: goal and state.
type IntentSummary = verbs.IntentSummary

// RevocationOut is the revocation, when the claim was reversed.
type RevocationOut = verbs.RevocationOut

// PolicyRef is a policy name, version and the tier it answered under
// (FR-508): receipts and admissions carry it so every surface can keep the
// verdict text adjacent to its policy.
type PolicyRef = verbs.PolicyRef
