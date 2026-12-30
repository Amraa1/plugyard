---
title: CLI commands for simulating EV chargers
description: Find Plugyard commands for starting sites, controlling chargers, inspecting OCPP logs, and scripting tests.
---

Run `plugyard --help` to see commands in your installed version. Add `--help` to a command, for example `plugyard site up --help`, for its arguments and flags.

## Open the Web UI

From v1.3.0, run `plugyard` or `plugyard ui` to open the Web UI in your browser. It runs until you press Ctrl+C. To keep it running without a terminal, use `plugyard ui --background`, which is also what the entry in your applications does. Run the command again to reopen the same server. Each user and Plugyard data directory has its own server. Use the same `PLUGYARD_DATA_DIR` for all commands if you set one.

| Task | Command |
| --- | --- |
| Keep it running without a terminal | `plugyard ui --background` |
| Start or reopen without launching a browser | `plugyard ui --no-open` |
| Require a specific port | `plugyard ui --port 8080` |
| Check the address without starting the UI | `plugyard ui status` |
| Stop the UI | `plugyard ui stop` |

The server listens on `127.0.0.1`. Check the terminal for the actual address. To switch ports, stop the UI and start it again.

Without `--port`, the UI starts from the port saved on its Preferences page, or 7455. If that port is unavailable, it tries the next 20 and shows a notice in the browser. With `--port`, that port must be free or already serving this UI.

Preferences also hold the theme, the sidebar state and the CSMS URL and protocol offered for new chargers. They are saved in `preferences.json` in the private `ui-` folder of the Plugyard data directory and do not change the defaults of other commands.

For manual access, open the `file://` link printed by `plugyard ui --no-open` on the same computer. It works once and expires after two minutes. Run the command again for a fresh link. Opening the HTTP address alone shows a page that says how to connect.

A browser session lasts up to 12 hours and survives a page refresh. After it expires, open Plugyard again or run `plugyard ui`. Stopping the server ends all its browser sessions.

Closing a tab leaves the UI running. Press Ctrl+C in its terminal, or run `plugyard ui stop` to quit. Sites, active transactions, the API and scenario runs continue independently.

## Start and stop chargers

| Task | Command |
| --- | --- |
| Create starter files | `plugyard init my-site --csms ws://localhost:9000/ocpp` |
| Check the site file in this directory | `plugyard site validate` |
| Start a site in the background | `plugyard site up -d` |
| List sites, including stopped sites | `plugyard sites -a` |
| Power off a site and bring it back from saved configuration | `plugyard site stop`, then `plugyard site start` |
| Take a site down and keep saved state | `plugyard site down` |
| Start a standalone charger | `plugyard run Chargerfile --csms ws://localhost:9000/ocpp --id CP-1 -d` |
| Power off or restart one charger | `plugyard stop CP-1` or `plugyard restart CP-1` |
| Power on a stopped charger | `plugyard start CP-1` |
| Simulate a sudden power cut | `plugyard kill CP-1` |
| Delete a stopped charger's saved state | `plugyard rm CP-1` |

Site commands normally use `site.yaml` in the current directory. Use `--file <path>` to select a site file or `-s <name>` to select an existing site where the command supports it. `site up` reads the site file and applies configuration changes. `site start` brings back a stopped site using its saved configuration. See the [site file reference](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#6-site-file) for configuration fields and examples.

## Create now and connect later

Use `--no-start` to prepare chargers before the CSMS is ready. For a standalone charger, run the first two commands to save it and check its name. Run the third when you want it to connect.

```sh
plugyard run Chargerfile --csms ws://localhost:9000/ocpp --id CP-1 --no-start
plugyard ps -a
plugyard start -s CP-1 CP-1
```

The first `CP-1` selects the implicit site. The second selects its charger. If the charger uses a password, set `PLUGYARD_CSMS_PASSWORD` before starting it. Plugyard does not save the password.

For a site named `depot` in `site.yaml`, use the same workflow.

```sh
plugyard site up -f site.yaml --no-start
plugyard ps -a
plugyard site start -s depot
```

Keep the original site file available if it supplies passwords. Chargers declared `connection: stopped` stay off when the site starts. Use `plugyard start -s depot CP-1` to power on one of them by ID.

Repeating the same creation command preserves saved state and brings a site taken down with `site down` back into view. A running site or a changed definition causes the command to fail without changing any chargers. To apply changes, use normal `run` or `site up`, which also starts the eligible chargers.

## Inspect and control chargers

| Task | Command |
| --- | --- |
| List chargers, including stopped ones | `plugyard ps -a` |
| Read a charger's settings and state | `plugyard inspect CP-1` |
| Follow one charger's OCPP messages | `plugyard logs CP-1 -f` |
| Read the site's last 20 log lines | `plugyard site logs --tail 20` |
| Show site power, energy, and message counts once | `plugyard stats --no-stream` |
| Wait for a charger to connect | `plugyard wait CP-1 online --timeout 30s` |
| Plug in an EV, present a tag, or unplug | `plugyard exec CP-1 plug`, `plugyard exec CP-1 tap 04A1B2C3`, `plugyard exec CP-1 unplug` |

Use a charge point ID or a charger name when selecting a charger. Commands that act on multiple chargers can take a quoted glob such as `'CP-*'`. Use `-s my-site` when the same charge point ID appears in two sites. `plugyard charger ls` is an alias for `plugyard ps`, and commands such as `logs`, `wait`, and `exec` also work under `plugyard charger`.

## Use Plugyard in scripts and CI

Use `wait` between an action and the next check. Here the site must already be running, and `04A1B2C3` stands for a test tag accepted by your CSMS.

```sh
plugyard wait CP-1 online -s my-site --timeout 30s &&
  plugyard exec CP-1 plug -s my-site &&
  plugyard exec CP-1 tap 04A1B2C3 -s my-site &&
  plugyard wait CP-1 charging -s my-site --timeout 30s
```

`wait` uses real time. It exits with `0` when the state is reached, `1` on timeout, or `2` for an invalid request. For structured output, use `--format json` on commands such as `ps`, `inspect`, `stats`, `logs`, and `scenario run`. `inspect` returns one object. Commands that list rows, such as `ps` and `logs`, emit one object per line.

```sh
plugyard ps -s my-site --format json
plugyard scenario validate scenario.yaml -s my-site
plugyard scenario run scenario.yaml -s my-site --fail-fast
```

See [Scenarios](../scenarios/) for writing YAML, setting the speed, and running individual steps.

## Tools and maintenance

| Command | Use it to |
| --- | --- |
| `plugyard api` | Find commands for starting the HTTP API, reading calls, and managing tokens. [API guide](../api/) |
| `plugyard agents` | Read the guide for AI agents. Use `agents skills` to install the skill or `agents mcp` to find connection instructions. [Using AI agents](../ai-agents/) |
| `plugyard schema scenario` | Print a JSON Schema. The other file types are `site` and `chargerfile`. |
| `plugyard info`, `plugyard version` | Check the build, supported OCPP versions, and local state, or print just the version. |
| `plugyard update --check`, `plugyard update` | Check for an available release or install it. |
| `plugyard uninstall --keep-data` | Remove the executable and keep saved chargers and logs. |
| `plugyard desktop add`, `plugyard desktop remove` | Add a launcher for the Web UI to your applications, or take it away. |

See the [command specification](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#4-command-reference) for detailed behavior, options, and output formats.
