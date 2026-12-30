---
title: HTTP API for simulated EV chargers
description: Inspect and control Plugyard chargers over HTTP, create scoped API tokens, and read the OpenAPI document.
---

Use the HTTP API when a script or service needs to read charger state, wait for a charger, see OCPP logs, or run a charger action. Use the [CLI](../cli/) for starting sites and managing configuration. For an AI client, see [Using AI agents](../ai-agents/#connect-an-mcp-client).

## Start the API

Start a [site](../quickstart/#connect-to-your-csms), then run:

```sh
plugyard api up -d
plugyard api status
curl --fail-with-body http://127.0.0.1:7070/v1/chargers
```

The default address is `127.0.0.1:7070`. It accepts local requests without a token while zero tokens exist. If your instance already has an API token, [authenticate the request](#authenticate-requests).

## Inspect and act on a charger

These examples use `CP-1` from the starter site. Leave the site running and use a test tag that your CSMS accepts.

```sh
curl --fail-with-body http://127.0.0.1:7070/v1/chargers/CP-1
curl --fail-with-body --json '{}' http://127.0.0.1:7070/v1/chargers/CP-1/plug
curl --fail-with-body --json '{"tag":"04A1B2C3"}' http://127.0.0.1:7070/v1/chargers/CP-1/tap
curl --fail-with-body 'http://127.0.0.1:7070/v1/chargers/CP-1/wait?state=charging&timeout=20s'
curl --fail-with-body 'http://127.0.0.1:7070/v1/chargers/CP-1/logs?tail=20'
curl --fail-with-body --json '{}' http://127.0.0.1:7070/v1/chargers/CP-1/unplug
```

`--json` sends a POST with `Content-Type: application/json`. Use `{}` for an action without options. A successful HTTP request can still contain a rejected tag outcome. Check `results` for an action and `reached` for a wait, which returns `false` on timeout.

| Request | Result |
| --- | --- |
| `GET /v1/chargers` | All chargers, including stopped ones |
| `GET /v1/chargers/{charger}` | One charger's state, settings, and connection details |
| `GET /v1/chargers/{charger}/wait?state=online` | Whether the requested state was reached within the timeout |
| `GET /v1/chargers/{charger}/logs?tail=20` | Recent charger events and OCPP messages |
| `POST /v1/chargers/{charger}/{action}` | One result per matched charger |

Use a charge point ID or charger name in `{charger}`. Actions, waits, and logs also accept globs. Add `?site=my-site` or append `&site=my-site` to an existing query when two sites use the same charge point ID. Use `evse` or `connector` to select an address where the action supports it. [Scenario action reference](../scenarios/#action-reference)

## Authenticate requests

Create a token scoped to the starter site. Copy the token when it is printed and set `PLUGYARD_API_TOKEN` in the environment of your client.

```sh
plugyard api token create dashboard --site my-site --read-only
curl --fail-with-body -H "Authorization: Bearer $PLUGYARD_API_TOKEN" http://127.0.0.1:7070/v1/chargers
```

A read-only token can inspect, wait, and read logs. To plug in an EV, create a separate token with action access and set `PLUGYARD_ACTION_TOKEN` in your client's environment to the token it prints. Use a running charger with a free connector.

```sh
plugyard api token create scenario-driver --site my-site
curl --fail-with-body \
  -H "Authorization: Bearer $PLUGYARD_ACTION_TOKEN" \
  --json '{}' \
  http://127.0.0.1:7070/v1/chargers/CP-1/plug
```

Once a token exists, every request needs a valid bearer token, including requests on loopback. `plugyard api token ls` lists token names and scopes. Revoke the example tokens with `plugyard api token rm dashboard scenario-driver`.

For a shared deployment, use HTTPS with `--tls-cert` and `--tls-key` or a reverse proxy that terminates TLS. A listener beyond loopback needs an API token. [API access rules](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#who-may-call)

## Get the OpenAPI document

Use `plugyard api spec` to print the OpenAPI JSON for your installed version, or request `/v1/openapi.json` from the running API. For request debugging, run `plugyard api logs --tail 20`. Stop the API with `plugyard api down` when finished. The site keeps running.

See the [HTTP API reference](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#14-the-http-api) for request parameters, response formats, and status codes.
