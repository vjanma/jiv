#!/usr/bin/env python3
"""Independent offline verifier for jiv ledgers (WS1.2, NFR-03, SC-04).

Verifies, with public tooling only (python3 stdlib, no jiv code):

  1. sequence numbers are contiguous from 1,
  2. every node's prev names the previous node's id (genesis: empty),
  3. every node id equals "sha256:" + sha256(statement bytes),
  4. every node's chain hash equals sha256(previous chain hash + node id),
  5. the derived head row matches the last node,
  6. every DSSE signature on every node verifies (Ed25519 over the DSSE
     PAE, RFC 8032 implemented below) against the public key bundle
     written by `jiv key-export`.

This script shares no code with the jiv implementation (which is Go) and
consults no private state: it is the independent verification path the
SC-04 mechanism descends from. The jiv team verified it end to end with
`--self-test` (RFC 8032 test vectors) plus Go-side round-trip tests.

Usage:
    python3 verifychain.py --ledger .jiv/ledger.db [--keys keys.public.json]
    python3 verifychain.py --self-test

Output: one JSON report on stdout; exit 0 iff ok, 1 otherwise.
"""
import argparse
import base64
import hashlib
import json
import sqlite3
import sys

DSSE_PAYLOAD_TYPE = "application/vnd.in-toto+json"
STATEMENT_TYPE = "https://in-toto.io/Statement/v1"

# ---- RFC 8032 Ed25519 verification (pure python, extended coordinates) ----

P = 2**255 - 19
L = 2**252 + 27742317777372353535851937790883648493


def _inv(x):
    return pow(x, P - 2, P)


D = -121665 * _inv(121666) % P
_I = pow(2, (P - 1) // 4, P)


def _xrecover(y):
    xx = (y * y - 1) * _inv(D * y * y + 1)
    x = pow(xx, (P + 3) // 8, P)
    if (x * x - xx) % P != 0:
        x = x * _I % P
    if (x * x - xx) % P != 0:
        return None
    if x % 2 != 0:
        x = P - x
    return x


_By = 4 * _inv(5) % P
_Bx = _xrecover(_By)
B = (_Bx % P, _By % P, 1, _Bx * _By % P)
IDENT = (0, 1, 1, 0)


def _point_add(p, q):
    x1, y1, z1, t1 = p
    x2, y2, z2, t2 = q
    a = (y1 - x1) * (y2 - x2) % P
    b = (y1 + x1) * (y2 + x2) % P
    c = t1 * 2 * D * t2 % P
    dd = z1 * 2 * z2 % P
    e = b - a
    f = dd - c
    g = dd + c
    h = b + a
    return (e * f % P, g * h % P, f * g % P, e * h % P)


def _point_mul(p, s):
    q = IDENT
    while s > 0:
        if s & 1:
            q = _point_add(q, p)
        p = _point_add(p, p)
        s >>= 1
    return q


def _point_equal(p, q):
    if (p[0] * q[2] - q[0] * p[2]) % P != 0:
        return False
    if (p[1] * q[2] - q[1] * p[2]) % P != 0:
        return False
    return True


def _point_decompress(s):
    if len(s) != 32:
        return None
    y = int.from_bytes(s, "little")
    sign = y >> 255
    y &= (1 << 255) - 1
    x = _xrecover(y)
    if x is None:
        return None
    if x & 1 != sign:
        x = P - x
    return (x, y, 1, x * y % P)


def ed25519_verify(public, msg, signature):
    """True iff signature (64 bytes) verifies over msg with public (32 bytes)."""
    if len(public) != 32 or len(signature) != 64:
        return False
    a = _point_decompress(public)
    if a is None:
        return False
    r = _point_decompress(signature[:32])
    if r is None:
        return False
    s = int.from_bytes(signature[32:], "little")
    if s >= L:
        return False
    h = int.from_bytes(hashlib.sha512(signature[:32] + public + msg).digest(), "little")
    return _point_equal(_point_mul(B, s), _point_add(r, _point_mul(a, h)))


def pae(payload_type, payload):
    """The DSSE pre-authentication encoding."""
    return (
        b"DSSEv1 "
        + str(len(payload_type)).encode()
        + b" "
        + payload_type.encode()
        + b" "
        + str(len(payload)).encode()
        + b" "
        + payload
    )


# ---- report shape (same keys as the Go verifier's JSON) ----

def emit(rep):
    print(json.dumps(rep))


def fail(rep, code, detail):
    rep["ok"] = False
    rep["error"] = code
    rep["detail"] = detail
    rep["text"] = f"{code}: {detail}"
    emit(rep)
    sys.exit(1)


def as_bytes(v):
    return v if isinstance(v, bytes) else str(v).encode("utf-8")


def load_bundle(path, rep):
    with open(path, "r", encoding="utf-8") as f:
        bundle = json.load(f)
    keys = {}
    for k in bundle.get("keys", []):
        if k.get("algorithm") != "ed25519":
            fail(rep, "E_SCHEMA", f"key bundle entry {k.get('identity')!r}: only algorithm ed25519 is supported")
        keys[k["identity"]] = base64.b64decode(k["public"])
    return keys


def verify(path, keys_path):
    keys = {}
    rep = {"ledger": path, "nodes": 0, "chain": "ok", "per_node": [],
           "ok": False, "error": "", "detail": "",
           "signatures_checked": keys_path is not None}
    if keys_path:
        rep["keys_source"] = keys_path
        keys = load_bundle(keys_path, rep)

    try:
        conn = sqlite3.connect(f"file:{path}?mode=ro", uri=True)
    except sqlite3.Error as e:
        fail(rep, "E_CORRUPT", f"ledger unreadable: {e}")
    conn.row_factory = sqlite3.Row

    names = {r["name"] for r in conn.execute("SELECT name FROM sqlite_master WHERE type = 'table'")}
    if "nodes" not in names or "head" not in names:
        fail(rep, "E_CORRUPT", "the file has no jiv ledger schema (nodes/head tables)")

    want_prev, running, want_seq = "", "", 1
    sigs_ok = 0
    for row in conn.execute(
        "SELECT seq, id, kind, prev, envelope, statement, chain FROM nodes ORDER BY seq"
    ):
        rep["nodes"] += 1
        seq, node_id, kind = row["seq"], row["id"], row["kind"]
        prev, chain = row["prev"] or "", row["chain"]
        stmt = as_bytes(row["statement"])
        node = {
            "seq": seq, "id": node_id, "kind": kind, "prev": prev,
            "chain": "ok", "signatures": "unchecked",
        }
        rep["per_node"].append(node)

        def broken(reason):
            node["chain"] = "corrupt"
            node["error"] = reason
            rep["chain"] = "corrupt"
            rep["detail"] = f"first bad sequence {seq}: {reason}"
            rep["text"] = f"chain corrupt: {rep['detail']}"
            emit(rep)
            sys.exit(1)

        if seq != want_seq:
            broken(f"sequence numbering gap (want {want_seq})")
        if prev != want_prev:
            broken(f"prev does not name {'genesis (empty)' if want_prev == '' else want_prev} of the previous node")
        if node_id != "sha256:" + hashlib.sha256(stmt).hexdigest():
            broken("node id does not match the digest of its stored statement")
        want_chain = hashlib.sha256((running + node_id).encode("ascii")).hexdigest()
        if chain != want_chain:
            broken("chain hash does not match sha256(prev chain hash + node id)")
        want_prev, running, want_seq = node_id, chain, seq + 1

        if keys_path is None:
            continue

        try:
            env = json.loads(as_bytes(row["envelope"]))
            if not isinstance(env, dict):
                raise ValueError("envelope is not an object")
            payload = base64.b64decode(env["payload"], validate=True)
            sigs = env["signatures"]
            if env.get("payloadType") != DSSE_PAYLOAD_TYPE:
                raise ValueError(f"unexpected payload type {env.get('payloadType')!r}")
            if not isinstance(sigs, list) or not sigs:
                raise ValueError("envelope carries no signatures")
            if payload != stmt:
                raise ValueError("envelope payload does not match the stored statement")
            statement = json.loads(payload)
            if not isinstance(statement, dict) or statement.get("_type") != STATEMENT_TYPE:
                raise ValueError("payload is not an in-toto v1 statement")
            pa = pae(DSSE_PAYLOAD_TYPE, payload)
        except Exception as e:  # malformed envelope: fail closed with the reason
            node["signatures"] = "bad"
            rep["error"] = "E_CORRUPT"
            rep["detail"] = f"sequence {seq}: envelope is not a valid DSSE envelope: {e}"
            rep["text"] = f"signature check failed: {rep['detail']}"
            emit(rep)
            sys.exit(1)

        signers = []
        for sig in sigs:
            keyid = sig.get("keyid")
            if keyid not in keys:
                node["signatures"] = "unknown_signer"
                rep["error"] = "E_UNKNOWN_SIGNER"
                rep["detail"] = f"sequence {seq}: no public key for signer {keyid!r} in the bundle"
                rep["text"] = f"signature check failed: {rep['detail']}"
                emit(rep)
                sys.exit(1)
            try:
                sig_bytes = base64.b64decode(sig["sig"], validate=True)
            except Exception:
                sig_bytes = b""
            if not ed25519_verify(keys[keyid], pa, sig_bytes):
                node["signatures"] = "bad"
                rep["error"] = "E_BAD_SIGNATURE"
                rep["detail"] = f"sequence {seq}: signature does not verify ({keyid!r})"
                rep["text"] = f"signature check failed: {rep['detail']}"
                emit(rep)
                sys.exit(1)
            signers.append(keyid)
        node["signatures"] = "ok"
        node["signers"] = signers
        sigs_ok += len(signers)

    # Head cross-check: the derived row must name the last node.
    if rep["nodes"]:
        head = conn.execute("SELECT seq, id FROM head WHERE one = 1").fetchone()
        last = rep["per_node"][-1]
        if head is None:
            rep["error"], rep["detail"] = "E_CORRUPT", "the head table has no row but the ledger has nodes"
        elif head["seq"] != last["seq"] or head["id"] != last["id"]:
            rep["error"], rep["detail"] = "E_CORRUPT", (
                f"head points at sequence {head['seq']} ({head['id']}); the last node is {last['seq']} ({last['id']})"
            )
        rep["head"], rep["head_seq"] = last["id"], last["seq"]
    elif conn.execute("SELECT COUNT(*) FROM head WHERE one = 1").fetchone()[0]:
        rep["error"], rep["detail"] = "E_CORRUPT", "the head table names a node but the ledger is empty"
    if rep["error"]:
        rep["text"] = f"head check failed: {rep['detail']}"
        emit(rep)
        sys.exit(1)

    rep["signatures_ok"] = sigs_ok
    rep["ok"] = True
    if rep["signatures_checked"]:
        rep["text"] = f"chain ok: {rep['nodes']} nodes, {sigs_ok} signatures ok against the key bundle (offline)"
    else:
        rep["text"] = f"chain ok: {rep['nodes']} nodes; signatures unchecked (no key bundle supplied)"
    emit(rep)
    sys.exit(0)


# ---- self-test: RFC 8032 test vectors, plus a negative case ----

def self_test():
    vectors = [
        (
            "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a",
            b"",
            "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b",
        ),
        (
            "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c",
            bytes([0x72]),
            "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00",
        ),
    ]
    for i, (pk_hex, msg, sig_hex) in enumerate(vectors, 1):
        pk, sig = bytes.fromhex(pk_hex), bytes.fromhex(sig_hex)
        if not ed25519_verify(pk, msg, sig):
            print(json.dumps({"ok": False, "error": "E_SELF_TEST", "detail": f"RFC 8032 vector {i} failed to verify"}))
            sys.exit(1)
        bad = bytearray(sig)
        bad[0] ^= 1
        if ed25519_verify(pk, msg, bytes(bad)):
            print(json.dumps({"ok": False, "error": "E_SELF_TEST", "detail": f"RFC 8032 vector {i} verified a bad signature"}))
            sys.exit(1)
    print(json.dumps({"ok": True, "text": "self-test ok: RFC 8032 test vectors 1-2 verify, bad signatures fail"}))
    sys.exit(0)


def main():
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--ledger", help="path to the jiv SQLite ledger")
    ap.add_argument("--keys", help="public key bundle from jiv key-export")
    ap.add_argument("--self-test", action="store_true", help="run RFC 8032 Ed25519 test vectors and exit")
    args = ap.parse_args()
    if args.self_test:
        self_test()
    if not args.ledger:
        ap.error("--ledger is required (or --self-test)")
    verify(args.ledger, args.keys)


if __name__ == "__main__":
    main()
