"""Deterministic fake external provider server for local Compose load & failure tests."""

import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class FakeProviderHandler(BaseHTTPRequestHandler):
    def _send_json(self, status: int, payload: dict) -> None:
        raw = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:
        if self.path == "/healthz":
            self._send_json(200, {"status": "ok"})
            return
        self._send_json(404, {"error": "not found"})

    def do_POST(self) -> None:
        length = int(self.headers.get("Content-Length", "0"))
        _ = self.rfile.read(length) if length > 0 else b""

        if self.path.endswith("/chat/completions"):
            self._send_json(
                200,
                {
                    "choices": [
                        {
                            "message": {
                                "role": "assistant",
                                "content": json.dumps(
                                    {
                                        "verdict": "Solid systems foundation, needs metrics.",
                                        "burnScore": 6,
                                        "roasts": [
                                            {
                                                "section": "Summary",
                                                "quote": "Backend engineer",
                                                "critique": "Quantify latency or throughput impact.",
                                            }
                                        ],
                                        "closingNote": "Add concrete numbers.",
                                    }
                                ),
                            }
                        }
                    ]
                },
            )
            return

        if self.path.endswith("/siteverify"):
            self._send_json(200, {"success": True})
            return

        self._send_json(200, {"ok": True})


if __name__ == "__main__":
    port = int(os.environ.get("PORT", "19000"))
    server = ThreadingHTTPServer(("0.0.0.0", port), FakeProviderHandler)
    print(f"Fake provider server listening on :{port}", flush=True)
    server.serve_forever()
