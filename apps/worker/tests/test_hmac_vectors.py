"""Cross-language HMAC contract tests shared with Go API."""

import json
from pathlib import Path

from app.security.hmac_auth import compute_signature, verify_hmac_headers

FIXTURES_PATH = Path(__file__).resolve().parents[3] / "tests" / "fixtures" / "hmac_vectors.json"


def test_shared_cross_language_hmac_vectors() -> None:
    data = json.loads(FIXTURES_PATH.read_text(encoding="utf-8"))
    vectors = data["vectors"]
    assert len(vectors) >= 3

    for vec in vectors:
        body_bytes = vec["body"].encode("utf-8")
        sig = compute_signature(
            secret=vec["secret"],
            timestamp=int(vec["timestamp"]),
            method=vec["method"],
            path=vec["path"],
            body=body_bytes,
        )
        assert sig == vec["expected_signature"], vec["name"]

        verify_hmac_headers(
            secret=vec["secret"],
            timestamp_header=str(vec["timestamp"]),
            signature_header=sig,
            method=vec["method"],
            path=vec["path"],
            body=body_bytes,
            now=int(vec["timestamp"]) + 10,
        )
