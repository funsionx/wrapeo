# Wrapeo

<img src="./public/wrapeo-logo.svg" alt="Logo" width="300">

Wrapeo is a shared catalog of small, versioned programs for teams and AI agents. Publish a procedure once, find it by what it does, and run it with new inputs whenever you need it. The run history records which version ran and what it returned.

A team can publish a small weather lookup once. Later, a colleague or an agent can find it by description, run it for another location, and summarize the result.

## How it works

1. **Publish.** A procedure has two files. `wrapeo.json` holds its name, description, and input and output schemas. `main.mjs` contains the JavaScript function.
2. **Find and run.** The `wrapeo` command-line tool searches the catalog and submits the input to Core. A Runner on company infrastructure executes the pinned version and returns its result.
3. **Inspect.** Wrapeo Core stores packages and run history in PostgreSQL. Use the `run_id` to retrieve the input, version, and result or error.

The CLI talks to Core over HTTPS. Core stores the catalog, queue, and journal in PostgreSQL. Runner uses a private Core API and starts a fresh Node.js sandbox for every job. Analytics lets people inspect runs and configure procedure credentials. [Codebase guide](docs/development.md)

Search uses the procedure name and description by default. The optional hybrid mode adds semantic search through pgvector and a compatible embeddings API. [Hybrid search setup](docs/operations.md#hybrid-search)

## Quick start

### Try locally

1. From the repository root, with Docker Compose, Go, and `openssl` installed, start Core, PostgreSQL, Runner, and Analytics, then build the CLI.

   ```sh
   make analytics-up
   make cli
   ```

2. Open the Analytics URL printed by `make analytics-up` and sign in as `admin` with the password in the printed file. In **Agent tokens**, create a token with `catalog:read`, `runs:execute`, and `versions:publish`. Copy the token and paste it at the CLI's hidden prompt.

   ```sh
   unset WRAPEO_URL WRAPEO_TOKEN
   ./bin/wrapeo auth login --url http://127.0.0.1:8080
   ./bin/wrapeo auth status
   ```

3. Publish the offline checklist, find it, run it with the supplied input, and read its history.

   ```sh
   ./bin/wrapeo publish ./examples/checklist
   ./bin/wrapeo find checklist
   ./bin/wrapeo run checklist --input ./examples/checklist/input.json
   ./bin/wrapeo runs checklist
   ```

   The result reports two of three tasks complete, with `Send the summary` remaining. You can also inspect the run in Analytics. [Local settings and Core-only startup](docs/operations.md#run-core-locally)

### Connect an agent

Deploy Core on a company server and give your agent its HTTPS URL. As an Analytics administrator, open **Agent tokens** and issue a token with `catalog:read` and `runs:execute`. For the publishing example below, also select `versions:publish`. Save the token as `WRAPEO_TOKEN` in the agent sandbox's secret settings. Analytics shows the value once. The agent needs a shell and the Wrapeo binary. Node.js is supplied by Runner. [Company installation](deploy/company/README.md#enable-agent-tokens)

Choose the CLI `.tar.gz` for the **sandbox's** OS and architecture and match the version of Core. Release downloads include `SHA256SUMS`. For a development build, use the matching CI artifact, or run `make cli` on a matching machine and attach `bin/wrapeo`. Give the agent a download link it can open or attach the archive. [Releases](https://github.com/funsionx/wrapeo/releases) · [CI builds](https://github.com/funsionx/wrapeo/actions/workflows/search.yml)

Replace the archive URL and Core address in this prompt.

```text
Download the Wrapeo CLI archive from CLI_ARCHIVE_URL into your sandbox, or
use the CLI file I attached. Extract an archive if needed and put wrapeo on
your PATH.
Run wrapeo auth login --url https://core.example.com using the WRAPEO_TOKEN
already supplied by the sandbox. Report the connection and permissions
without printing the token.
If you need command syntax, check wrapeo COMMAND --help.
```

#### Ask the agent to write and run a procedure

This example uses the US National Weather Service's free forecast API. Its `/points/{latitude},{longitude}` response links to the forecast for those coordinates. Requests identify the application with a User-Agent. [National Weather Service API](https://www.weather.gov/documentation/services-web-api)

```text
Write a Wrapeo procedure called weather-outlook. Put wrapeo.json and main.mjs
in ./weather-outlook. Use the National Weather Service API at api.weather.gov
and a descriptive User-Agent. Accept latitude, longitude, and days as JSON.
Find the forecast URL from the points endpoint and return three daytime
periods for Seattle, with the date, temperature in Fahrenheit, precipitation
chance, and a short outlook for each day.

Use wrapeo publish on the procedure, then search for "weather forecast" with
wrapeo find. Run the slug you published with wrapeo run. Pass
'{"latitude":47.6062,"longitude":-122.3321,"days":3}' to --input as one argument.
If the slug is taken on this Core, publish under a unique slug. Show the
manifest and JSON receipts in short excerpts, then summarize the actual result.
```

[Runnable reference package](examples/weather-outlook) · [Full manifest](examples/weather-outlook/wrapeo.json) · [JavaScript source](examples/weather-outlook/main.mjs) · [Input](examples/weather-outlook/input.json)

#### Follow the JSON

These excerpts come from one run on November 29, 2026. The description is shortened, and the IDs and forecast will vary.

**The procedure and its input.** The agent writes `wrapeo.json` to describe what can be passed to the procedure and what it returns. `main.mjs` performs the HTTP requests.

```json
{
  "slug": "weather-outlook",
  "description": "Fetch a multi-day weather forecast…",
  "format_version": 1,
  "runtime": "node26-esm",
  "input_schema": {
    "type": "object",
    "required": ["latitude", "longitude", "days"]
  },
  "output_schema": {
    "type": "object",
    "required": ["source", "timezone", "forecast"]
  }
}
```

The run input contains the coordinates and the number of daytime periods to return.

```json
{ "latitude": 47.6062, "longitude": -122.3321, "days": 3 }
```

**Publish.** `wrapeo publish ./weather-outlook` uploads the manifest and code. It returns a version ID and a digest of the contents.

```json
{
  "version_id": "fcc3e0de-d252-4779-89bf-55e557ada4af",
  "content_digest": "6dd101eb8fcb479398642acf493e8fbe3776aafc3a1d3a7cf32313046bace0b6"
}
```

**Find.** `wrapeo find "weather forecast"` returns matching active versions. The agent picks the hit with the slug it published.

```json
[
  {
    "slug": "weather-outlook",
    "description": "Fetch a multi-day weather forecast…",
    "version_id": "fcc3e0de-d252-4779-89bf-55e557ada4af"
  }
]
```

**Run and summarize.** Pass JSON inline for a short request or pass the path to a JSON file with `--input`. The CLI runs the selected version in the sandbox and records the result in Core.

```sh
wrapeo run weather-outlook --input '{"latitude":47.6062,"longitude":-122.3321,"days":3}'
```

This example shows three forecast periods.

```json
{
  "run_id": "23a80def-4d13-4e22-b9f2-c771b2020ad0",
  "version_id": "fcc3e0de-d252-4779-89bf-55e557ada4af",
  "status": "succeeded",
  "input": { "latitude": 47.6062, "longitude": -122.3321, "days": 3 },
  "output": {
    "source": "National Weather Service",
    "timezone": "America/Los_Angeles",
    "forecast": [
      {
        "date": "2026-11-29",
        "temperature_f": 49,
        "precipitation_pct": 86,
        "outlook": "Light Rain"
      },
      {
        "date": "2026-11-30",
        "temperature_f": 52,
        "precipitation_pct": 95,
        "outlook": "Light Rain"
      },
      {
        "date": "2026-12-01",
        "temperature_f": 50,
        "precipitation_pct": 55,
        "outlook": "Light Rain Likely"
      }
    ]
  }
}
```

The agent can summarize this as “Seattle stays near 50°F, with light rain most likely on Monday.” Use `wrapeo inspect RUN_ID` to retrieve the saved record.

## Update a procedure

Publish a candidate, run it on the same input, and activate it when ready. Earlier runs retain their original version ID. [Version and history commands](docs/operations.md#update-a-procedure)

By default, `wrapeo run` submits the input to Core for execution in a Runner sandbox. Core stores run inputs and outputs in the journal. `WRAPEO_LEGACY_EXECUTION=1` selects local Node.js 26 on a compatible Core and runs the procedure with the CLI user’s permissions. [Execution and troubleshooting](docs/operations.md#troubleshoot-a-run)

## Documentation

- [Codebase guide](docs/development.md) covers the entry points, request flows, and integration tests.
- [Operations guide](docs/operations.md) covers configuration, troubleshooting, hybrid search, and telemetry.
- [OpenAPI](api/openapi.yaml) defines the HTTP API, procedure packages, and run history.
