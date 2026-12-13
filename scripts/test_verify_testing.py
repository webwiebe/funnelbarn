#!/usr/bin/env python3
"""The SpanBarn half of scripts/verify-testing.sh gates staging, so its
outcomes are proven against a local stub: a trace that shows up late passes,
a trace that never shows up fails, and a rejected key fails at once.

Issue #639: the check asked once, a few minutes before SpanBarn could answer.

Run with:  python3 -m unittest discover -s scripts -p 'test_*.py'
"""

from __future__ import annotations

import json
import subprocess
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent / "verify-testing.sh"

EMPTY = (200, {"traces": []})
FOUND = (200, {"traces": [{"root_operation": "maintenance.purge"}]})
REJECTED = (401, {"error": "unauthorized"})


class Stub:
    """FunnelBarn and SpanBarn in one server. Trace lookups get the given
    answers in order, and the last one repeats."""

    def __init__(self, answers: list):
        self.lookups = 0
        stub = self

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):  # noqa: N802
                if self.path.startswith("/api/v1/traces"):
                    status, body = answers[min(stub.lookups, len(answers) - 1)]
                    stub.lookups += 1
                    self.answer(status, body)
                else:
                    self.answer(200, {"status": "ok"})

            def do_POST(self):  # noqa: N802
                self.rfile.read(int(self.headers.get("Content-Length", 0)))
                self.answer(200, {"value": False}, {"Server-Timing": "app;dur=1.0"})

            def answer(self, status, body, headers=None):
                payload = json.dumps(body).encode()
                self.send_response(status)
                for name, value in (headers or {}).items():
                    self.send_header(name, value)
                self.send_header("Content-Length", str(len(payload)))
                self.end_headers()
                self.wfile.write(payload)

            def log_message(self, *args):
                pass

        self.server = HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.url = f"http://127.0.0.1:{self.server.server_port}"


class SpanLookupTest(unittest.TestCase):
    def run_script(self, answers: list, wait: str, require: str = "1", probe: str = "1"):
        stub = Stub(answers)
        self.addCleanup(stub.server.server_close)
        self.addCleanup(stub.server.shutdown)
        env = {
            "PATH": "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin",
            "PROBE_SECONDS": probe,
            "SPANBARN_URL": stub.url,
            "SPANBARN_TOKEN": "stub",
            "SPANBARN_REQUIRE": require,
            "SPANBARN_WAIT_SECONDS": wait,
            "SPANBARN_RETRY_SECONDS": "0",
        }
        result = subprocess.run(
            ["bash", str(SCRIPT), stub.url, "key", "flag"],
            capture_output=True, text=True, env=env, timeout=60,
        )
        return result, stub

    def test_passes_when_the_trace_is_already_there(self):
        result, stub = self.run_script([FOUND], wait="60")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(stub.lookups, 1)

    def test_waits_for_a_trace_that_shows_up_late(self):
        result, stub = self.run_script([EMPTY, EMPTY, FOUND], wait="60")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(stub.lookups, 3)

    def test_fails_when_the_wait_runs_out(self):
        result, _ = self.run_script([EMPTY], wait="0")
        self.assertEqual(result.returncode, 1)
        self.assertIn("HTTP 200", result.stderr)

    def test_a_rejected_key_fails_without_waiting(self):
        result, stub = self.run_script([REJECTED], wait="60")
        self.assertEqual(result.returncode, 1)
        self.assertIn("HTTP 401", result.stderr)
        self.assertEqual(stub.lookups, 1)

    def test_a_miss_only_warns_when_the_trace_is_not_required(self):
        result, _ = self.run_script([EMPTY], wait="0", require="0")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("WARN", result.stderr)


    def test_a_deadline_already_past_still_takes_one_probe_sample(self):
        # A host that stalls past the deadline before the first check used to
        # report "no probe samples were taken".
        result, _ = self.run_script([FOUND], wait="60", probe="0")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("samples=1 ", result.stdout)


if __name__ == "__main__":
    unittest.main(verbosity=2)
