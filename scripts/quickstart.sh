#!/bin/sh
# Runs the specification's quickstart validation scenario (Contracts section)
# against a fresh sample repository with the jiv binary, printing each
# command and its output. Used to produce the README transcript.
#
#   go build -o bin/jiv ./cmd/jiv && sh scripts/quickstart.sh
set -eu

JIV=${JIV:-"$(cd "$(dirname "$0")/.." && pwd)/bin/jiv"}
WORK=${WORK:-"$(mktemp -d)"}
export GIT_AUTHOR_NAME=vj GIT_AUTHOR_EMAIL=vj@example.com GIT_COMMITTER_NAME=vj GIT_COMMITTER_EMAIL=vj@example.com
export JIV_PRINCIPAL=${JIV_PRINCIPAL:-user:vj@example.com}

say() { printf '\n$ %s\n' "$*"; }
run() { say "$*"; "$@"; }
field() { python3 -c 'import json,sys; d=json.load(sys.stdin)
for k in sys.argv[1].split("."):
    d=d[k]
print(d)' "$1"; }

# --- a sample partner repository -------------------------------------------
mkdir -p "$WORK/repo/src/parser" "$WORK/repo/.jiv/checks"
cd "$WORK/repo"
cat > src/parser/reader.py <<'EOF'
def read(path):
    return open(path).read().splitlines()
EOF
cat > .jiv/checks/ci.sh <<'EOF'
#!/bin/sh
# The repository's existing CI, wrapped as the check the default policy requires.
set -e
python3 -c "import ast, sys; ast.parse(open('src/parser/reader.py').read())"
grep -q 'def read' src/parser/reader.py
echo "ci: parser compiles and exports read()"
EOF
git init -q -b main
git add -A
git commit -q -m "initial parser"
printf '$ # sample repository at %s, one commit on main\n' "$WORK/repo"

# --- the quickstart ----------------------------------------------------------
run "$JIV" init

say "$JIV" intend '"make CSV parser streaming"' --footprint '"src/parser/**"'
"$JIV" intend "make CSV parser streaming" --footprint "src/parser/**" | tee "$WORK/intend.json"
I=$(field intent < "$WORK/intend.json")

say "$JIV" adopt --host git-worktree --locator ../wt-a --intent '$I'
"$JIV" adopt --host git-worktree --locator ../wt-a --intent "$I" | tee "$WORK/adopt.json"
A=$(field attempt < "$WORK/adopt.json")

say '# ... agent edits in ../wt-a ...'
cat > ../wt-a/src/parser/reader.py <<'EOF'
import io

def read(path):
    with io.open(path) as f:
        for line in f:
            yield line.rstrip("\n")
EOF

say "$JIV" claim --attempt '$A' --stamp --fulfills --rationale '"stream lines instead of reading the whole file"'
"$JIV" claim --attempt "$A" --stamp --fulfills --rationale "stream lines instead of reading the whole file" | tee "$WORK/claim.json"
C=$(field claim < "$WORK/claim.json")

run git -C ../wt-a log -1 --format=%B

say "$JIV" verify '$C' --wait
"$JIV" verify "$C" --wait

say "$JIV" admit '$C' --mode local
"$JIV" admit "$C" --mode local

run git log --oneline main

say "$JIV" why src/parser/reader.py:1 --human
"$JIV" why src/parser/reader.py:1 --human

say "$JIV" why src/parser/reader.py:1 --budget 120
"$JIV" why src/parser/reader.py:1 --budget 120

say "$JIV" compare '$C'
"$JIV" compare "$C" --human || true

# --- offline verification (NFR-03): public tooling only ----------------------
# Export the public half of the keystore; the bundle is what a third party
# (or another machine) holds to verify the chain and signatures offline.

say "$JIV" key-export --out keys.public.json
"$JIV" key-export --out keys.public.json

say "$JIV" verify-chain --keys keys.public.json --human
"$JIV" verify-chain --keys keys.public.json --human

printf '\n$ # ledger and worktrees left at %s\n' "$WORK"
