---
title: Run the EV charger simulator with Docker
description: Start three OCPP chargers from the Plugyard image or add a persistent simulator and MCP endpoint to a Docker Compose stack.
---

The [Plugyard image](https://hub.docker.com/r/amraa1/plugyard) runs on Linux amd64 and arm64. It ships with three OCPP 1.6J chargers, `CP-1` through `CP-3`. Start your CSMS first and register those IDs if it requires registration.

## Run the starter site

For Docker Desktop with a CSMS on your host machine:

```sh
docker run --rm -d --name plugyard -e CSMS_URL=ws://host.docker.internal:9000/ocpp amraa1/plugyard:latest
docker exec plugyard plugyard wait CP-1 online
docker exec plugyard plugyard ps
docker exec plugyard plugyard logs CP-1 --tail 20
docker stop plugyard
```

On Linux, add `--add-host host.docker.internal:host-gateway` before the image name and ensure your CSMS listens on an address the container can reach. Set `CSMS_URL` to your own WebSocket endpoint if it runs elsewhere.

To try a charge before stopping the container, run the `plug` and `tap` actions from the [first-charge guide](../quickstart/#start-and-stop-a-transaction) using `docker exec plugyard plugyard` in place of `plugyard`.

## Add Plugyard to a Compose stack

Copy the [Compose example directory](https://github.com/Amraa1/plugyard/tree/main/examples/docker) with `compose.yaml`, `site.yaml`, and `Chargerfile`. Choose a published image tag under `image` to keep runs reproducible, then set `CSMS_URL` under `environment`. For a CSMS service called `csms` on the same Compose network, use `ws://csms:9000/ocpp`.

Run these commands from the directory that contains `compose.yaml`. Save the token printed by the first command if you plan to use the HTTP API or MCP.

```sh
docker compose run --rm plugyard api token create local-dev
docker compose up -d plugyard
docker compose exec plugyard plugyard wait CP-1 online
docker compose logs plugyard
```

- The `/site` mount contains `site.yaml` and its Chargerfiles. For your existing stack, point that read-only mount at your Plugyard site directory.
- The named `/data` volume keeps saved chargers, logs, and API tokens when Compose replaces the container.
- The example publishes API port `7070`. For local use, bind it to `127.0.0.1:7070:7070` under `ports`. For shared deployments, see [API access and tokens](../api/#authenticate-requests) or [MCP setup](../ai-agents/#connect-an-mcp-client).

Run `docker compose down` to stop Plugyard when using the example as its own stack. If you added it to an existing stack, use `docker compose stop plugyard` to stop only the simulator.
