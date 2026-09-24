# The generated engine must cover the action registry one-to-one (Article VI
# parity): all nine operations — the eight verbs plus the bootstrap init —
# generated from contracts/http/openapi.yaml. This pins the "generated from
# the frozen contract" acceptance criterion at test level; the CI drift job
# pins it at pipeline level.
import jiv_client.api.bootstrap.init as init_module
import jiv_client.api.verbs.admit as admit_module
import jiv_client.api.verbs.adopt as adopt_module
import jiv_client.api.verbs.claim as claim_module
import jiv_client.api.verbs.compare as compare_module
import jiv_client.api.verbs.intend as intend_module
import jiv_client.api.verbs.revoke as revoke_module
import jiv_client.api.verbs.verify as verify_module
import jiv_client.api.verbs.why as why_module

OPERATIONS = [
    init_module,
    intend_module,
    adopt_module,
    claim_module,
    verify_module,
    compare_module,
    admit_module,
    revoke_module,
    why_module,
]


def test_exposes_all_nine_registry_operations():
    for module in OPERATIONS:
        assert callable(module.sync_detailed), f"missing sync_detailed in {module.__name__}"
        assert callable(module.asyncio_detailed), f"missing asyncio_detailed in {module.__name__}"


def test_generated_error_model_preserves_the_fr802_fields():
    from jiv_client.models.error import Error

    parsed = Error.from_dict(
        {
            "code": "E_TOKEN_EXPIRED",
            "message": "credential expired",
            "what_failed": "token exp < now",
            "why": "tokens expire",
            "example": "run jiv auth login",
            "details": {"task": "T-51"},
        }
    )
    assert parsed.code == "E_TOKEN_EXPIRED"
    assert parsed.message == "credential expired"
    assert parsed.what_failed == "token exp < now"
    assert parsed.why == "tokens expire"
    assert parsed.example == "run jiv auth login"
    assert parsed.details == {"task": "T-51"}
