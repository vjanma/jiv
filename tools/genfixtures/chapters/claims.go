package chapters

// claims.go is the claims + verification chapter (spec chapters
// `requirements` FR-3xx and FR-4xx): claim construction and authorship,
// content-store refs and TTLs, receipt record rules, memo keys and D-22
// reuse, the retry and stop rules, expiry display, and the declared
// expected failures for the surfaces that do not exist yet (FR-407's
// second-opinion engine, FR-409's regeneration flow).
//
// This file fixes the chapter pattern the later chapter files copy:

// Per-chapter builders. One file per spec chapter, one exported builder
// (Claims here) returning []fixture. Shared machinery — chains, statement
// builders, canonical encoding, finish — stays in gen.go; a chapter file
// only composes scenarios and declares requirements.

// Naming. Fixtures are named cl-<behavior>, kebab-case, unique across the
// whole corpus (the generator panics on a collision). Envelope fixtures
// are judged by the graph checker; verb fixtures (type "verb") by the
// in-process verb checker, which scaffolds a real repository, seeds the
// ledger prefix through the graph, and invokes the verb through the
// action registry.

// Classes. Every envelope fixture carries a type — happy (the law
// accepts), boundary (the edge of a rule), adversarial (an attack on it)
// — set via typed(). Verb fixtures carry type "verb" (the why chapter's
// convention): their verdict is judged in-process, and the requirement
// rows they map carry the class story in their descriptions.

// Fail first (repo rule): the chapter's contract tests in claims_test.go
// landed before these builders; the builders below fill them in. This
// stub keeps the package compiling at the fail-first commit; the tests
// fail because the chapter has no fixtures yet.

// Fixture classes for the chapter. Envelope fixtures carry one of the
// three classes; verb fixtures carry type "verb" (the why chapter's
// convention — judged in-process by the verb checker).
const (
	typeHappy       = "happy"
	typeBoundary    = "boundary"
	typeAdversarial = "adversarial"
	typeVerb        = "verb"
)

// The scaffold's base file set: the claim verb fixtures materialize
// exactly these bytes as the scaffold commit, so the attempt's base tree
// digest is gitTreeDigest(scaffoldFileSet()) by construction. The AC-7
// self-test in claims_test.go recomputes it through real git.
const scaffoldReadme = "fixture workspace\n"

func scaffoldFileSet() M {
	return M{"README.md": scaffoldReadme}
}

// Claims builds the claims + verification chapter's fixtures.
func Claims() []fixture {
	return nil
}
