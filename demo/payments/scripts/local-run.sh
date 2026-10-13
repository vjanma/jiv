#!/bin/sh
# Plays the whole demo locally through the real jiv binary, no Cloudflare:
# baseline repo -> intent -> three agent attempts -> claims -> independent
# checks -> admit (A and B denied, C admitted, A and B recorded as lost) -> why.
#
#   scripts/local-run.sh <path-to-jiv-binary> <empty-work-dir>
#
# The hosted version replaces the worktrees with Artifacts forks; the jiv
# commands are the same.
set -eu
JIV=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
WORK=$2
DEMO=$(cd "$(dirname "$0")/.." && pwd)
export GIT_AUTHOR_NAME=demo GIT_AUTHOR_EMAIL=demo@example.com GIT_COMMITTER_NAME=demo GIT_COMMITTER_EMAIL=demo@example.com
export JIV_PRINCIPAL=${JIV_PRINCIPAL:-user:owner@example.com}
field() { python3 -c "import json,sys; print(json.load(sys.stdin)['$1'])"; }

mkdir -p "$WORK" && cd "$WORK"
[ -e proj ] && { echo "refusing: $WORK/proj exists" >&2; exit 1; }
mkdir proj && cd proj
cp -R "$DEMO/src" "$DEMO/test" "$DEMO/package.json" .
mkdir -p .jiv && cp -R "$DEMO/.jiv/checks" "$DEMO/.jiv/policy.yaml" .jiv/
git init -q -b main && git add -A && git commit -q -m "payments-demo baseline"
"$JIV" init >/dev/null && "$JIV" init --sign-policy >/dev/null
git add -A && git commit -q -m "jiv: init with payments-demo@1"

INTENT=$("$JIV" intend "make POST /charge idempotent" --footprint "src/**" | field intent)
echo "intent  $INTENT"
for a in a b c; do
  ATTEMPT=$("$JIV" adopt "../wt-$a" --intent "$INTENT" --producer "agent:demo/$a" | field attempt)
  cp "$DEMO/agents/$a/handler.js" "../wt-$a/src/handler.js"
  CLAIM=$("$JIV" claim "$ATTEMPT" --stamp --rationale-file "$DEMO/agents/$a/RATIONALE.md" | field claim)
  echo "$CLAIM" > "../claim-$a"
  echo "agent $a  claim $CLAIM"
done
for a in a b c; do "$JIV" verify "$(cat ../claim-$a)" >/dev/null; done
for a in a b c; do
  printf 'admit %s  ' "$a"
  "$JIV" admit "$(cat ../claim-$a)" | field text || true
done
LINE=$(grep -n "updateIdempotency" src/handler.js | head -1 | cut -d: -f1)
echo
echo "why src/handler.js:$LINE"
"$JIV" why "src/handler.js:$LINE" --human | head -20
