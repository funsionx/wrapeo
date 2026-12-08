"""Check admin authorization and inspect real CLI runs through Analytics SSR."""

import argparse
import json
import os
import subprocess
from urllib.error import HTTPError
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, request, fp, code, msg, headers, newurl):
        return None


def smoke(cli, username, history_run):
    origin = os.environ["WRAPEO_ANALYTICS_ORIGIN"]
    opener = build_opener(NoRedirect())
    run = json.loads(subprocess.check_output([cli, "runs", "hello", "--limit", "1"], timeout=15))["runs"][0]
    run_path = f"/runs/{run['run_id']}"
    version_path = f"/versions/{run['version_id']}"

    def request(path, code, *, form=None, from_origin=None, cookie=None):
        headers = {}
        if cookie:
            headers["Cookie"] = cookie
        if from_origin is not None:
            headers["Origin"] = from_origin
        data = urlencode(form).encode() if form is not None else None
        if data is not None:
            headers["Content-Type"] = "application/x-www-form-urlencoded"
        try:
            response = opener.open(Request(origin + path, data=data, headers=headers), timeout=10)
        except HTTPError as error:
            response = error
        with response:
            if response.code != code:
                location = response.headers.get("Location")
                raise RuntimeError(f"{path}: expected HTTP {code}, got {response.code} ({location})")
            return response.read(), response.headers

    def require(condition, description):
        if not condition:
            raise RuntimeError(description)

    request("/healthz", 200)
    login_page, login_headers = request("/sign-in", 200)
    require(b"Sign in to Analytics" in login_page and login_headers.get("Referrer-Policy") == "same-origin",
            "sign-in form did not render with its same-origin form policy")
    body, headers = request(run_path, 307)
    require(urlsplit(headers["Location"]).path == "/sign-in" and b"Hi, Wrapeo!" not in body,
            "a private deep link did not redirect to sign-in")
    credentials = {"username": username, "password": os.environ["ANALYTICS_SMOKE_PASSWORD"]}
    request("/sign-in", 403, form=credentials, from_origin="https://example.invalid")
    _, rejected = request("/sign-in", 303, form={**credentials, "password": "wrong"}, from_origin=origin)
    require(rejected["Location"] == "/sign-in?notice=invalid" and not rejected.get("Set-Cookie"),
            "invalid credentials created a session")
    _, signed_in = request("/sign-in", 303, form=credentials, from_origin=origin)
    session = signed_in["Set-Cookie"]
    require(signed_in["Location"] == "/" and "httponly" in session.lower() and "samesite=strict" in session.lower(),
            "sign-in did not set the expected session cookie")
    session_cookie = session.split(";", 1)[0]
    started_on = run["started_at"][:10]

    for path, expected in [
        ("/", b"Run activity"),
        ("/procedures?q=hello", b"hello"),
        (f"/runs?status=succeeded&from={started_on}&to={started_on}", run["run_id"].encode()),
        ("/runs?from=2000-02-01&to=2000-01-01", b"Check the date range"),
        (run_path, b"Hi, Wrapeo!"),
        (version_path, b"Last 3 runs"),
    ]:
        body, headers = request(path, 200, cookie=session_cookie)
        require(body.lower().startswith(b"<!doctype html>") and expected in body and "no-store" in headers.get("Cache-Control", ""),
                f"{path}: expected server-rendered data with private caching disabled")

    if history_run:
        path = f"/runs/{history_run}"
        body, _ = request(path, 200, cookie=session_cookie)
        require(b"upgrade-account" in body and b"42" in body,
                f"{path}: the old credentialed run or its provider result did not survive")

    request("/sign-out", 403, form={}, from_origin="https://example.invalid", cookie=session_cookie)
    request(run_path, 200, cookie=session_cookie)
    request("/sign-out", 303, form={}, from_origin=origin, cookie=session_cookie)
    request(run_path, 307, cookie=session_cookie)
    print("Analytics rendered real run and version data and enforced sign-in, origin, and logout checks.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", required=True)
    parser.add_argument("--username", default="smoke-admin")
    parser.add_argument("--history-run")
    args = parser.parse_args()
    smoke(args.cli, args.username, args.history_run)
