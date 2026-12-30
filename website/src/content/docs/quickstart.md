---
title: Test a CSMS without charging hardware
description: Connect three simulated OCPP chargers to your CSMS from the command line, run a first charge, and read the messages. No charger or car needed.
---

Plugyard plays the chargers and the cars. You bring the server that they talk to. This guide uses the command line. To click instead, follow [First charge in the Web UI](../web-ui/).

## What you need

- A CSMS for OCPP 1.6J and its WebSocket address. The examples use `ws://localhost:9000/ocpp`.
- The charge point IDs `CP-1`, `CP-2` and `CP-3` registered there, if it only accepts chargers it knows.
- An RFID tag that it accepts. A test tag is only text, such as `04A1B2C3`.

### If you have no CSMS

[SteVe](https://github.com/steve-community/steve) is an open-source CSMS that you can run on your computer. Its README explains how to start it with Docker. With its default settings, chargers connect to:

```text
ws://localhost:8180/steve/websocket/CentralSystemService
```

Add the three charge points and an OCPP tag in its web pages before you continue. You can also read the [example transaction](#example-transaction) first, to see what a successful run looks like.

## Install Plugyard

[Download Plugyard](../download/) for Windows, macOS or Linux, then open a new terminal and check that it is there.

If you already have a 0.3.x site, read the [upgrade notes](https://github.com/Amraa1/plugyard/blob/main/CHANGELOG.md) before updating its files and restarting.

```sh
plugyard version
```

If you already have Docker, you can use the [container quickstart](../docker/) instead.

## Connect to your CSMS

Start the CSMS, then run these commands from a terminal. Replace the WebSocket URL with the one used by your CSMS.

```sh
plugyard init my-site --csms ws://localhost:9000/ocpp
cd my-site
plugyard site up -d
plugyard wait CP-1 online
plugyard ps
```

`init` writes three files. `Chargerfile` defines the charger model, `site.yaml` sets up the CSMS URL and charge point IDs, and `scenario.yaml` defines timed actions. Plugyard appends each charge point ID to the base URL. Here `CP-1` connects to `ws://localhost:9000/ocpp/CP-1`.

The CSMS now sees three chargers. If a charger stays `connecting` or `offline`, check the WebSocket URL, registration, and the charger log with `plugyard logs CP-1 --tail 20`.

For an OCPP 2.0.1 CSMS, follow the [OCPP 2.0.1 charger setup](../sites-and-chargers/ocpp-201/) before starting a site.

## Start and stop a transaction

Replace `04A1B2C3` with your accepted test tag.

```sh
plugyard exec CP-1 plug
plugyard exec CP-1 tap 04A1B2C3
plugyard wait CP-1 charging
plugyard exec CP-1 unplug
plugyard logs CP-1 --tail 20
```

The log shows both directions of the OCPP exchange. Look for `Authorize` and `StartTransaction` after the tap, then `StopTransaction` after unplugging.

### Example transaction

This excerpt is from Plugyard v1.0.0 running against a local test CSMS. The CSMS accepted the tag and returned a transaction ID.

```text
$ plugyard wait CP-1 online
CP-1: online

$ plugyard exec CP-1 plug
$ plugyard exec CP-1 tap 04A1B2C3
$ plugyard wait CP-1 charging
CP-1: connector 1 is charging

$ plugyard exec CP-1 unplug
$ plugyard logs CP-1 --tail 20
2026-12-09T11:45:17.931+08:00 CP-1 > [2,"7ba68db75cf9b08c615791b1fa29dae5","StartTransaction",{"connectorId":1,"idTag":"04A1B2C3","meterStart":0,"timestamp":"2026-12-09T03:45:17.929Z"}]
```

## Run a scenario

The starter scenario plugs in the three EVs, starts charging, faults one charger, clears the fault, and unplugs the EVs. Set the test tag in `scenario.yaml`. Check the plan before running it.

```sh
plugyard scenario validate scenario.yaml
plugyard scenario run scenario.yaml
```

To run the 20-minute scenario in about 20 seconds, shut down the chargers with `plugyard site stop`, then bring them back up with `plugyard site up -d --speed 60`. Wait for all three chargers to reconnect with `plugyard wait 'CP-*' online` before running the scenario.

The [Scenario YAML guide](../scenarios/) shows how to write your own scenario and lists the fields each action accepts.

## Clean up

Run `plugyard site down` from the site directory. It stops the chargers and keeps their data. Delete the `my-site` directory if you no longer need the files. To see the commands for keeping a site running or stopping one charger at a time, see the [CLI reference](../cli/).

## Troubleshoot the connection

If `plugyard wait CP-1 online` times out, run `plugyard inspect CP-1` to check the charge point ID and the effective connection settings. Check that the CSMS is reachable from where Plugyard runs and accepts the charger's OCPP version. A boot response of `Pending` or `Rejected` leaves the charger in `connecting`.

If the charger is online but never reaches `charging` after a tap, check the CSMS response in the charger log and retry with a tag registered for your test.
