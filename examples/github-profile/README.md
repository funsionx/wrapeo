# GitHub profile with a procedure secret

This procedure asks GitHub which account owns the supplied token. Core sends a bearer token to `GET https://api.github.com/user` and returns only `login` and `html_url`. The manifest names `$GITHUB_TOKEN`, and Analytics holds its value. This endpoint requires no additional permissions on a fine-grained personal access token. [GitHub REST API](https://docs.github.com/en/rest/users/users#get-the-authenticated-user)

## Publish and configure

1. Start the local stack with `make analytics-up`. Use a Wrapeo agent token with `versions:publish`, `catalog:read`, and `runs:execute` for this walkthrough. From the repository root, publish the example.

   ```sh
   wrapeo publish ./examples/github-profile
   ```

2. In Analytics, open **Procedures → github-profile**. Choose **Approve this version**, then **Grant access** to the published version for the Wrapeo token used by your CLI.
3. In **Agent tokens**, choose **Invite for secret setup** on the row for that same Wrapeo token. Enter `github-profile` in **Procedure slug** and select **Create one-time link**. Open the link yourself and save your GitHub token in `GITHUB_TOKEN`. [Create a fine-grained GitHub token](https://github.com/settings/personal-access-tokens/new)

If an existing setup link reports that the procedure is inaccessible, grant the agent token access to the selected version under **Version grants**. Reopen the procedure in the existing setup session if the session is still active.

## Run

```sh
wrapeo find github-profile
wrapeo run github-profile --input '{}'
```

The run receipt has an `output` like this, with the login and profile URL for your account.

```json
{
  "login": "example-user",
  "html_url": "https://github.com/example-user"
}
```
