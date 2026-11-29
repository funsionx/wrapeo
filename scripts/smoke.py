"""Exercise the documented package and the release CLI against a fresh Compose stack."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode
from urllib.request import Request, urlopen

from openapi_schema_validator import OAS31Validator
from openapi_spec_validator import validate
from openapi_spec_validator.readers import read_from_filename


def wait_for_core(query):
    base_url = os.environ.get("WRAPEO_URL", "http://127.0.0.1:8080")
    url = f"{base_url.rstrip('/')}/v1/procedures?{urlencode({'q': query})}"
    request = Request(url, headers={"Authorization": "Bearer " + os.environ["WRAPEO_TOKEN"]})
    deadline = time.monotonic() + 30
    while True:
        try:
            with urlopen(request, timeout=1) as response:
                if response.status != 200:
                    raise RuntimeError(f"unexpected readiness status {response.status}")
            return
        except HTTPError:
            raise
        except (URLError, TimeoutError):
            if time.monotonic() >= deadline:
                raise
            time.sleep(0.25)


def smoke(cli, spec):
    document, _ = read_from_filename(str(spec))
    validate(document)
    publication = document["paths"]["/v1/procedures/{slug}/versions"]["post"]
    example = publication["requestBody"]["content"]["application/json"]["example"]
    query = document["paths"]["/v1/procedures"]["get"]["parameters"][0]["example"]
    slug = example["manifest"]["slug"]

    def check(value, schema_ref):
        validator = OAS31Validator({**document, "$ref": schema_ref}, format_checker=OAS31Validator.FORMAT_CHECKER)
        validator.validate(value)
        return value

    def call(*args):
        result = subprocess.run([cli, *map(str, args)], check=True, stdout=subprocess.PIPE, text=True, timeout=60)
        return json.loads(result.stdout)

    def require(condition, message):
        if not condition:
            raise RuntimeError(message)

    check(example, "#/components/schemas/Publication")
    wait_for_core(query)
    with tempfile.TemporaryDirectory(prefix="wrapeo-smoke-") as workdir:
        package = Path(workdir)
        (package / "wrapeo.json").write_text(json.dumps(example["manifest"]), encoding="utf-8")
        source = package / "main.mjs"
        source.write_text(example["source"], encoding="utf-8")
        input_path = package / "input.json"
        input_path.write_text('{"name":"Wrapeo"}', encoding="utf-8")

        first = check(call("publish", package), "#/components/schemas/Version")
        found = call("find", query, "--json")
        require(found and found[0]["slug"] == slug and found[0]["version_id"] == first["version_id"],
                "the OpenAPI search example did not find the published active version")
        check(found[0], "#/components/schemas/SearchResult")
        old = check(call("run", slug, "--input", input_path), "#/components/schemas/RunRecord")
        require(old["version_id"] == first["version_id"] and old["output"] == "Hello, Wrapeo!",
                "the first run did not produce the documented greeting")
        require(call("inspect", old["run_id"]) == old, "the journal did not retain the first result")

        source.write_text('export async function run(input) { return "Hi, " + input.name + "!"; }',
                          encoding="utf-8")
        candidate = check(call("publish", package, "--parent", first["version_id"]),
                          "#/components/schemas/Version")
        chosen = call("activate", slug, candidate["version_id"], "--expect", first["version_id"])
        require(chosen == candidate, "activation did not return the candidate")
        new = check(call("run", slug, "--input", input_path), "#/components/schemas/RunRecord")
        require(new["version_id"] == candidate["version_id"] and new["output"] == "Hi, Wrapeo!",
                "a new run did not use the activated version")
        page = check(call("runs", slug, "--limit", "1"), "#/components/schemas/RunPage")
        require(len(page["runs"]) == 1 and page["runs"][0]["run_id"] == new["run_id"],
                "history did not start with the latest run")
        previous = check(call("runs", slug, "--limit", "1", "--cursor", page["next_cursor"]),
                         "#/components/schemas/RunPage")
        require(len(previous["runs"]) == 1 and previous["runs"][0]["run_id"] == old["run_id"],
                "history cursor did not reach the previous version")
        print(f"OpenAPI examples passed on {slug}. Versions {first['version_id']} -> "
              f"{candidate['version_id']}. Runs {old['run_id']}, {new['run_id']}.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cli", type=Path, required=True)
    parser.add_argument("--spec", type=Path, default=Path("api/openapi.yaml"))
    args = parser.parse_args()
    smoke(args.cli.resolve(strict=True), args.spec)
