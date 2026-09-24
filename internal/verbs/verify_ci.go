package verbs

// The CI wrapper verifier (T-32, FR-403): it invokes the repository's
// existing CI for a candidate tree, parses the machine-readable result
// document, and emits a receipt whose evidence blobs carry the raw CI
// output (plaintext under .jiv/evidence per D-27 until T-35). The verifier
// signs the receipt; the core never signs for a verifier (Article IV).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"jiv.dev/jiv/internal/digest"
	"jiv.dev/jiv/internal/errs"
	"jiv.dev/jiv/internal/repo"
)

// ciConfig is .jiv/ci/<check>.json: how to invoke the repository's existing
// CI for one candidate tree. The single field is the shell command that
// triggers the repo's CI for the tree handed to it in the environment
// (JIV_TREE, JIV_CLAIM, JIV_CHECK, JIV_REPO, JIV_EXEC), waits for the run,
// and prints the machine-readable result document on stdout — the output of
// `gh run view <id> --json conclusion` works as-is.
type ciConfig struct {
	Invoke string `json:"invoke"`
}

// verifierForCheck picks the verifier adapter for a check: the CI wrapper
// when the repository declares one (.jiv/ci/<check>.json), the local shell
// verifier otherwise. A broken declaration is a named error, never a
// silent fallback (Article VII).
func verifierForCheck(r *repo.Repo, check string, timeout time.Duration) (checkVerifier, error) {
	cfg, def, ok, err := loadCIConfig(r, check)
	if err != nil {
		return nil, err
	}
	if ok {
		return &ciWrapper{repo: r, check: check, timeout: timeout, cfg: *cfg, def: def}, nil
	}
	return &shellVerifier{repo: r, check: check, timeout: timeout}, nil
}

// loadCIConfig reads .jiv/ci/<check>.json and its raw bytes. ok is false
// when the repository declares no wrapper for the check.
func loadCIConfig(r *repo.Repo, check string) (*ciConfig, []byte, bool, error) {
	path := filepath.Join(r.JivDir, "ci", check+".json")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, errs.Internal(err)
	}
	var cfg ciConfig
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, nil, false, ciConfigErr(path, err)
	}
	if strings.TrimSpace(cfg.Invoke) == "" {
		return nil, nil, false, ciConfigErr(path, errors.New("invoke is empty"))
	}
	return &cfg, b, true, nil
}

func ciConfigErr(path string, err error) error {
	return errs.New("E_CI_CONFIG", "CI wrapper config is not valid",
		fmt.Sprintf("%s: %v", path, err),
		"the only field is invoke: a shell command that triggers the repository's existing CI for the candidate tree and prints its machine-readable result document (docs/ci-wrapper.md)", "")
}

// ---- the wrapper adapter ----

// ciWrapper runs one check through the repository's existing CI. Its
// identity is verifier:ci/<check>, distinct from any producer identity
// (Article IV), and it signs its own receipts.
type ciWrapper struct {
	repo    *repo.Repo
	check   string
	timeout time.Duration
	cfg     ciConfig
	def     []byte
}

func (v *ciWrapper) ID() string { return "verifier:ci/" + v.check }

// Kind is the receipt's verifier.kind.
func (v *ciWrapper) Kind() string { return "ci" }

// InputName labels the memo-key input contributed by Version's digest.
func (v *ciWrapper) InputName() string { return "ci-config" }

// Version is the short digest of the wrapper config, so re-wiring a check's
// CI invocation changes its memo key and re-runs it.
func (v *ciWrapper) Version() (string, digest.Digest) {
	d := digest.SHA256(v.def)
	return d.Value[:12], d
}

// Run triggers the repository's existing CI once and returns the execution
// record. A parsed result document wins over the command's exit code: forge
// CLIs often exit non-zero for a failed run, which is check-failure, not an
// invocation failure. Anything the wrapper cannot parse is inconclusive —
// infrastructure-error, never pass (Article VII).
func (v *ciWrapper) Run(ctx context.Context, tree digest.Digest, claimID string) (map[string]any, error) {
	execID := "exec-" + shortRandom()
	started := v.repo.Now()
	rec := func(state string, output []byte) (map[string]any, error) {
		ex := map[string]any{"exec_id": execID, "started": rfc3339(started), "ended": rfc3339(v.repo.Now()), "state": state, "evidence": []map[string]any{}}
		if len(output) > 0 {
			d, err := v.repo.WriteEvidence(output)
			if err != nil {
				return nil, err
			}
			ex["evidence"] = []map[string]any{{"kind": d.Kind, "value": d.Value, "media_type": "text/plain"}}
		}
		return ex, nil
	}
	cctx, cancel := context.WithTimeout(ctx, v.timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, "sh", "-c", v.cfg.Invoke)
	cmd.Dir = v.repo.Root
	cmd.Env = append(os.Environ(),
		"JIV_CHECK="+v.check, "JIV_CLAIM="+claimID, "JIV_TREE="+tree.String(), "JIV_REPO="+v.repo.Root, "JIV_EXEC="+execID)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	header := fmt.Sprintf("check=%s exec=%s tree=%s invoke=%s\n---\n", v.check, execID, tree.String(), v.cfg.Invoke)
	output := append([]byte(header), out.Bytes()...)
	if cctx.Err() == context.DeadlineExceeded {
		return rec("timeout", append(output, []byte(fmt.Sprintf("---\ntimeout after %s\n", v.timeout))...))
	}
	state := parseCIResult(out.Bytes())
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			output = append(output, []byte(fmt.Sprintf("---\ninvoke exit %d\n", ee.ExitCode()))...)
		} else {
			output = append(output, []byte("---\n"+err.Error()+"\n")...)
		}
	}
	return rec(state, output)
}

// ---- result-document parsing ----

// parseCIResult maps a machine-readable CI result document to one of the
// receipt's closed execution states (FR-403). The document is a JSON object
// with a conclusion field in the forge's conclusion vocabulary (GitHub
// Actions by default). The last JSON object on the output wins, so invoke
// commands may print progress first. Anything unparseable or unknown is
// inconclusive — infrastructure-error — never pass (Article VII).
func parseCIResult(out []byte) string {
	if s, ok := conclusionOf(out); ok {
		return mapCIConclusion(s)
	}
	for _, line := range trailingLines(out) {
		if s, ok := conclusionOf([]byte(line)); ok {
			return mapCIConclusion(s)
		}
	}
	return "infrastructure-error"
}

// trailingLines returns the non-empty lines of out in reverse order.
func trailingLines(out []byte) []string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return lines
}

func conclusionOf(b []byte) (string, bool) {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return "", false
	}
	s, _ := m["conclusion"].(string)
	return s, s != ""
}

// mapCIConclusion maps the GitHub Actions run-conclusion vocabulary onto the
// receipt's closed state set. skipped, neutral and startup_failure ran no
// check, so they verify nothing: inconclusive.
func mapCIConclusion(c string) string {
	switch c {
	case "success":
		return "pass"
	case "failure":
		return "check-failure"
	case "cancelled":
		return "cancelled"
	case "timed_out":
		return "timeout"
	default:
		return "infrastructure-error"
	}
}
