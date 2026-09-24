# Client test suite, defined from the WS9.2 acceptance criteria before the
# facade was written. The server is a contract-fixture server serving recorded
# bodies (clients/fixtures/) — no live WS6 ledger server exists yet, so every
# wire behavior asserted here is behavior the frozen contract pins.
#
# Run from clients/python: pytest tests/
import pytest
from fixture_server import FixtureServer

from jiv import JivApiError, JivClient

CLAIM = "sha256:" + "c" * 64


@pytest.fixture()
def server():
    with FixtureServer() as fixture_server:
        yield fixture_server


@pytest.fixture()
def client(server):
    return JivClient(base_url=server.url, token="test-token")


class TestBearerAuth:
    """bearerAuth per openapi.yaml; WS3 per-run tokens per contracts/identity/tokens.md §9."""

    def test_bearer_token_attached_on_verb_calls(self, client, server):
        out = client.intend({"goal": "Fix the payment retry loop", "footprint": ["payments/retry.go"]})
        assert out.intent.startswith("sha256:")
        sent = server.requests[-1]
        assert sent["path"] == "/v0/intend"
        assert sent["authorization"] == "Bearer test-token"

    def test_init_requires_no_bearer(self, server):
        anonymous = JivClient(base_url=server.url)
        out = anonymous.init({"principal": "user:vj"})
        assert out.principal == "user:vj"
        assert out.policy.ref == "default@0"

    def test_rejected_credential_surfaces_the_frozen_error(self, server):
        """tokens.md §3: an expired per-run token is refused with E_TOKEN_EXPIRED."""
        expired = JivClient(base_url=server.url, token="expired-token")
        with pytest.raises(JivApiError) as excinfo:
            expired.intend({"goal": "x"})
        assert excinfo.value.code == "E_TOKEN_EXPIRED"
        assert excinfo.value.status == 401


class TestResponseDecoding:
    def test_admit_returns_the_verdict_with_policy_adjacent(self, client):
        """Article III (policy adjacency) and FR-508 (verdict wording)."""
        out = client.admit({"claim": CLAIM})
        assert out.decision == "admit"
        assert out.state == "admitted"
        assert out.policy.name == "default"
        assert out.policy.version == 0
        assert out.text.startswith("admitted under policy default@0")
        assert out.mode == "local"

    def test_verify_rides_budget_and_paging_and_decodes_receipts(self, client, server):
        """FR-803 budget, paging params, and the FR-402/D-22 receipt shape with memo_hits."""
        out = client.verify({"claims": [CLAIM]}, budget=500, page=1, per_page=10)
        sent = server.requests[-1]
        assert sent["query"] == {"budget": "500", "page": "1", "per_page": "10"}
        assert out.policy.name == "default"
        assert len(out.per_claim) == 1
        verification = out.per_claim[0]
        assert verification.memo_hits == 1
        assert verification.receipts[0].check == "unit-tests"
        assert verification.receipts[0].verifier == "ci-wrapper:run-123"


class TestTypedErrors:
    def test_compare_surfaces_the_fr802_teaching_shape(self, client):
        with pytest.raises(JivApiError) as excinfo:
            client.compare({"claims": [CLAIM]})
        err = excinfo.value
        assert err.code == "E_NOT_IMPLEMENTED"
        assert "compare is not implemented" in err.message
        assert "T-51" in err.what_failed
        assert "fail closed" in err.why
        assert "jiv compare" in err.example
        assert err.details == {"task": "T-51"}
        assert err.status == 400
