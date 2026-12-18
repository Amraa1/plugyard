---
title: Use Plugyard with AI agents
description: Install the Plugyard CLI skill for Codex or Claude Code, or connect an MCP client to inspect and control virtual OCPP chargers.
---

Use the CLI skill with an agent that can run commands where Plugyard is installed. Use MCP to let an agent inspect and control chargers in a running site over HTTP.

## Install the CLI skill

Run this from the project directory where your coding agent works. Node.js is needed for the skill installer.

```sh
plugyard agents skills
```

Follow the installer prompts to select your coding agent. To install the skill and create starter site files in one command, use `plugyard init --agents`. For a manual install, copy the `skills/plugyard` folder from the source tag for your [installed release](https://github.com/Amraa1/plugyard/releases) into `.agents/skills/` for Codex or `.claude/skills/` for Claude Code.

Tell the agent to run `plugyard agents guide` first. The command prints the guide for the installed release. To read the same guide from the Docker image, run `docker run --rm amraa1/plugyard:latest agents guide`.

## Connect an MCP client

With a [site running](../quickstart/#connect-to-your-csms), start the local API:

```sh
plugyard api up -d
plugyard api status
```

Run `plugyard agents mcp` to see local API status and setup commands for Codex and Claude Code.

Set up your agent with **Streamable HTTP** at `http://127.0.0.1:7070/mcp`. If you have created an API token, configure the `Authorization: Bearer <token>` header. The loopback API accepts calls without that header while there are zero tokens.

For Claude Code against the loopback API with zero tokens:

```sh
claude mcp add --transport http plugyard http://127.0.0.1:7070/mcp
```

For a shared deployment, use the deployment's HTTPS endpoint with `/mcp` and create an API token for the agent. You can limit its access to one site with `plugyard api token create agent --site my-site` or make it read-only with `--read-only`. All clients need a token once you create one. [API access and tokens](../api/#authenticate-requests)

> List my chargers. Plug an EV into CP-1, tap with my test RFID tag, wait for charging, and show me the CSMS response.

Useful tools include `list_chargers`, `inspect_charger`, `plug`, `tap`, `wait_for_state`, and `read_logs`. With a read-only token, the client sees only the tools that inspect, wait, or read logs. Stop a locally started API with `plugyard api down`.
