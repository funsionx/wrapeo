"""Loopback-only API fixture for the account-summary example."""

import hmac
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit


token_file = Path(sys.argv[1])


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        request = urlsplit(self.path)
        if request.path != "/summary" or parse_qs(request.query) != {"month": ["2026-11"]}:
            self.send_error(404)
            return

        token = token_file.read_text().strip()
        provided = self.headers.get("Authorization", "").encode()
        if not hmac.compare_digest(provided, f"Bearer {token}".encode()):
            self.send_error(401)
            return

        # Deliberately include the synthetic token in a field Core must discard.
        body = json.dumps({"count": 3, "provider_debug": token}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, _format, *_args):
        pass


HTTPServer(("127.0.0.1", 18142), Handler).serve_forever()
