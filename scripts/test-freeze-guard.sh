#!/usr/bin/env bash
# Regression harness for the contracts freeze guard
# (scripts/contracts-freeze-guard.sh, wired into .github/workflows/ci.yml).
#
# Builds a synthetic origin whose tag history mirrors this repo's real one —
# a root commit tagged contracts-v0.0, then later contracts-v* tags landing
# on main via commits that edit contracts/ (upstream: contracts-v0.3/v0.4 both
# on 32eebd3) — then runs the guard in CI-like shallow clones and asserts the
# three behaviours that must hold:
#
#   1. a branch cut from an older main with NO contracts/ edits passes, even
#      though newer contracts-v* tags landed on main in the meantime (the
#      phantom-deletion failure that hit PR #7 and PR #12);
#   2. a branch that edits contracts/ without a contracts-v* tag on its head
#      fails, citing the freeze rule (contracts/README.md);
#   3. a branch that edits contracts/ WITH a contracts-v* tag on its head
#      passes.
#
# Plus the preserved skip: no contracts-v* tags on the remote at all.
#
# Everything happens under a mktemp directory; this checkout's contracts/ is
# never touched. Clones use file:// so --depth is honored (local paths would
# ignore it), mirroring the shallow checkout actions/checkout performs.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
guard="$here/contracts-freeze-guard.sh"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

fail=0
check() { # check <name> <want_rc> <got_rc> <output> [want_regex]
  local name=$1 want=$2 got=$3 out=$4 re=${5:-}
  if [ "$got" -ne "$want" ]; then
    echo "FAIL $name: exit $got, want $want"
    printf '%s\n' "$out" | sed 's/^/    /'
    fail=1
    return
  fi
  if [ -n "$re" ] && ! grep -qF "$re" <<<"$out"; then
    echo "FAIL $name: exit $got ok, but output is missing '$re'"
    printf '%s\n' "$out" | sed 's/^/    /'
    fail=1
    return
  fi
  echo "ok   $name"
}

run_guard() { # run_guard <clone-dir> <pr-head-sha> -> sets rc and out
  rc=0
  out=$(cd "$1" && PR_HEAD_SHA="$2" "$guard" 2>&1) || rc=$?
}

# --- synthetic origin: mirrors the real contracts-v* tag progression -------
origin="$work/origin.git"
seed="$work/seed"
git init --bare -b main "$origin" >/dev/null
git init -b main "$seed" >/dev/null
git -C "$seed" remote add origin "$origin"
git -C "$seed" config user.name  guard-test
git -C "$seed" config user.email guard-test@example.com

c() { # c <repo> <file> <content> <message>
  local repo=$1 file=$2 content=$3 msg=$4
  mkdir -p "$repo/$(dirname "$file")"
  printf '%s\n' "$content" > "$repo/$file"
  git -C "$repo" add -A
  git -C "$repo" commit -qm "$msg"
}

c "$seed" README.md "seed" "c0: root"
git -C "$seed" tag contracts-v0.0
c "$seed" app.go "package main" "c1: feature work on main"
cut=$(git -C "$seed" rev-parse HEAD)
c "$seed" contracts/claim.schema.json '{"v":1}' "c2: contracts v0.1"
git -C "$seed" tag contracts-v0.1
c "$seed" contracts/verdict.schema.json '{"v":1}' "c3: contracts v0.2"
git -C "$seed" tag contracts-v0.2
git -C "$seed" push -q origin main refs/tags/contracts-v0.0 refs/tags/contracts-v0.1 refs/tags/contracts-v0.2

# Feature branch cut from the older main (c1, before v0.1/v0.2 landed), with
# a non-contracts commit — the exact shape of PR #7 and PR #12.
git -C "$seed" checkout -q -b feature "$cut"
c "$seed" app.go "package main // feature" "c4: feature work, no contracts edits"
feature_head=$(git -C "$seed" rev-parse feature)
git -C "$seed" push -q origin feature

clone_shallow() { # clone_shallow <dir> — CI-like: depth 1 of main only
  git clone -q --depth=1 --branch main --single-branch "file://$origin" "$1" 2>/dev/null
  git -C "$1" config user.name  guard-test
  git -C "$1" config user.email guard-test@example.com
}

# --- case 1: older-main branch, no contracts/ edits -> passes ---------------
w1="$work/w1"
clone_shallow "$w1"
run_guard "$w1" "$feature_head"
check "case 1: old-main branch, no contracts edits, newer tags on main" 0 "$rc" "$out" \
  "No PR-authored contracts/ changes"

# --- case 2: contracts/ edit without a tag -> fails with the citation -------
w2="$work/w2"
clone_shallow "$w2"
git -C "$w2" checkout -q -b edit origin/main
printf '{"v":2}\n' > "$w2/contracts/claim.schema.json"
git -C "$w2" commit -aqm "c5: edit a frozen contract"
edit_head=$(git -C "$w2" rev-parse HEAD)
run_guard "$w2" "$edit_head"
check "case 2: contracts edit, no tag on head" 1 "$rc" "$out" "contracts/README.md"
if ! grep -q "contracts/claim.schema.json" <<<"$out"; then
  echo "FAIL case 2: error output does not name the changed file"
  printf '%s\n' "$out" | sed 's/^/    /'
  fail=1
fi

# --- case 3: contracts/ edit with a contracts-v* tag on head -> passes ------
w3="$work/w3"
clone_shallow "$w3"
git -C "$w3" checkout -q -b edit2 origin/main
printf '{"v":2}\n' > "$w3/contracts/claim.schema.json"
git -C "$w3" commit -aqm "c6: edit a frozen contract, tagged"
edit2_head=$(git -C "$w3" rev-parse HEAD)
git -C "$w3" tag -a contracts-v0.3 -m "contracts v0.3" "$edit2_head"
git -C "$w3" push -q origin refs/tags/contracts-v0.3
run_guard "$w3" "$edit2_head"
check "case 3: contracts edit with contracts-v* tag on head" 0 "$rc" "$out" \
  "carries a contracts-v* tag"

# --- case 4: no contracts-v* tags on the remote -> guard skips --------------
origin2="$work/origin2.git"
git clone -q --bare --single-branch --branch main --no-tags "file://$origin" "$origin2"
w4="$work/w4"
git clone -q "file://$origin2" "$w4" 2>/dev/null
run_guard "$w4" "$(git -C "$w4" rev-parse HEAD)"
check "case 4: no contracts-v* tags anywhere -> skip" 0 "$rc" "$out" \
  "freeze guard skipped"

if [ "$fail" -ne 0 ]; then
  echo "freeze-guard harness: FAILED"
  exit 1
fi
echo "freeze-guard harness: all cases passed"
