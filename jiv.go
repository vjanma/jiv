// Package jiv is the public Go SDK for jiv (WS9.1, D-01): a claim ledger and
// admission gate for code written by AI agents.
//
// jiv is library-first (docs/SPEC.html, Article I): every feature is a
// library function first and the CLI is a thin shell over it. This package
// exposes that library under the module path. A Client is an open
// repository; its methods are the eight verbs of the action registry
// (Article X), so what the CLI prints, this SDK returns.
//
// A claim's journey — the path every integration walks:
//
//	client, _, err := jiv.Init(dir, jiv.InitOptions{Principal: "user:vj@example.com"})
//	if err != nil {
//		return err
//	}
//	defer client.Close()
//
//	intent, _ := client.Intend(ctx, jiv.IntendInput{Goal: "make CSV parser streaming", Footprint: []string{"src/parser/**"}})
//	attempt, _ := client.Adopt(ctx, jiv.AdoptInput{Locator: wt, Intent: intent.Intent})
//	claim, _ := client.Claim(ctx, jiv.ClaimInput{Attempt: attempt.Attempt, Stamp: true})
//	_, _ = client.Verify(ctx, jiv.VerifyInput{Claims: []string{claim.Claim}, Wait: true})
//	admit, _ := client.Admit(ctx, jiv.AdmitInput{Claim: claim.Claim, Mode: "local"})
//
// Errors are always *Error: a named, teaching error whose five fields —
// code, message, what_failed, why, example — travel unchanged across every
// jiv surface (FR-802).
//
// Revoke is a registered stub in this build: calling it returns
// E_NOT_IMPLEMENTED naming the spec task, never a guess (Article VII).
// compare is real since T-51. The generated HTTP client is a follow-up
// within WS9.
//
// # Stability
//
// This package is jiv's public Go contract. Names here move only with a
// deliberate versioned change; the internal packages are not part of the
// surface and may change without notice. The exported types are aliases of
// the core's In/Out shapes, so the SDK, the CLI and the HTTP API share one
// wire format and cannot drift (Article VI).
package jiv
