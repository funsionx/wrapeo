# Account summary with a procedure credential

This procedure calls an HTTPS API for an invoice count. The manifest declares a fixed GET endpoint, the allowed `month` query parameter, and the one response field exposed to the procedure. `$BILLING_TOKEN` is the name of the credential entered in Analytics.

1. Copy this directory and replace the example URL in `wrapeo.json` with your own trusted public HTTPS API. It should accept a bearer token, accept `month=2026-11`, and return an object such as `{"count":3}`.
2. From a CLI authenticated with publication access, publish the copied package with `wrapeo publish ./account-summary`. If you already published the retired version of this example, publish the copy with `--parent OLD_VERSION_ID`. During setup, enter the candidate ID and pass `--version VERSION_ID` to test it before activation.
3. In Analytics, approve the credential operation for the published version and grant the chosen agent token access to it. In **Agent tokens**, create a credential setup link for that token. Open the link in your browser and save your provider token under `BILLING_TOKEN`.
4. From the CLI authenticated with the granted agent token, run:

```sh
wrapeo run account-summary --input '{"month":"2026-11"}'
```

The run result contains `{"count":3}` if the provider returns that value. Use `wrapeo inspect RUN_ID` to see the receipt. The execution kind is `server`. Update or remove the provider token from the credential setup form.

[Deploy Runner and Analytics](../../deploy/company/README.md) · [Procedure access](../../docs/operations.md#protect-a-procedure)
