#!/usr/bin/env bash
# Contracts freeze guard — wired into .github/workflows/ci.yml (pull_request only).
#
# Freeze rule (contracts/README.md): contracts/ is frozen at the most recent
# contracts-v* tag; a diff against it may land only on a head that carries a
# new contracts-v* tag (BUILD-PLAN M0 exit).
#
# Detection uses merge-base semantics: the PR head is diffed against the point
# it diverged from the default branch, so only commits this PR authored can
# trip the guard. A direct diff against the latest tag misreads contracts/
# files that landed on the default branch after this branch was cut as
# PR-authored deletions, failing PRs that never touched contracts/ (PR #7 and
# PR #12 after contracts-v0.3/v0.4 landed). Regression-tested by
# scripts/test-freeze-guard.sh.
#
# Environment:
#   PR_HEAD_SHA   head sha of the pull_request (falls back to HEAD)
#   JIV_BASE_REF  default branch to merge-base against (default: main)
set -euo pipefail

base_ref="${JIV_BASE_REF:-main}"

git fetch --force origin 'refs/tags/contracts-v*:refs/tags/contracts-v*'

latest=$(git tag -l 'contracts-v*' | sort -V | tail -1)
if [ -z "$latest" ]; then
  echo "No contracts-v* tag found to diff against — freeze guard skipped."
  exit 0
fi

head_sha="${PR_HEAD_SHA:-HEAD}"
if ! git cat-file -e "$head_sha^{commit}" 2>/dev/null; then
  # No --depth here on purpose: merge-base below needs the head's real history.
  git fetch --force origin "+$head_sha"
fi

# Full history for both sides: CI checkouts are shallow, and merge-base needs
# the common ancestor. Unshallowing matters even when the tag fetches above
# already brought older objects in — the shallow graft hides the checked-out
# tip's parents, which alone defeats merge-base traversal.
is_shallow=$(git rev-parse --is-shallow-repository 2>/dev/null || echo false)
if [ "$is_shallow" = "true" ]; then
  git fetch --force --unshallow origin
else
  git fetch --force origin "+refs/heads/${base_ref}:refs/remotes/origin/${base_ref}"
fi

base=$(git merge-base "$head_sha" "refs/remotes/origin/${base_ref}" 2>/dev/null || true)
if [ -z "$base" ]; then
  echo "::error::Could not determine the merge base between the PR head (${head_sha}) and origin/${base_ref}. Freeze rule (contracts/README.md): refusing to run the guard without a base — this is CI plumbing, not a freeze violation."
  exit 1
fi

changed=$(git diff --name-only "$base" "$head_sha" -- contracts/)
if [ -z "$changed" ]; then
  echo "No PR-authored contracts/ changes (merge base ${base}) — freeze rule satisfied."
  exit 0
fi

if git tag --points-at "$head_sha" | grep -q '^contracts-v'; then
  echo "PR head $head_sha carries a contracts-v* tag — freeze rule satisfied."
  exit 0
fi

echo "contracts/ files changed by this PR (vs merge base ${base}; frozen at ${latest}):"
echo "$changed" | sed 's/^/  /'
echo "::error::contracts/ changed in this PR (vs merge base ${base}, frozen at ${latest}) but the PR head (${head_sha}) carries no contracts-v* tag. Freeze rule (contracts/README.md): contracts are frozen — a change requires a new contracts-vX.Y tag plus sign-off from every named consumer, never an in-place edit of a frozen contract while consumers build against it."
exit 1
