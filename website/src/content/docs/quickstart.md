---
title: Run your first charge
description: Connect three virtual OCPP 1.6J chargers to your CSMS, start a charging transaction, and inspect the messages in Plugyard.
---

You need a CSMS that accepts OCPP 1.6J over WebSocket. The walkthrough uses `ws://localhost:9000/ocpp`. Register the charge point IDs `CP-1`, `CP-2`, and `CP-3` if your CSMS requires it, and have an RFID tag that it accepts.

If you're exploring without a CSMS, jump to the [example transaction](#example-transaction) to see what a successful run looks like.

## Install Plugyard

Download the archive for your system from the [v0.3.1 release](https://github.com/Amraa1/plugyard/releases/tag/v0.3.1), unpack it, and put the executable on your `PATH`. The release also provides checksums for the archives. [Installation options](https://github.com/Amraa1/plugyard/blob/v0.3.1/README.md#install)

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

`init` writes three files. `Chargerfile` defines the charger model, `site.yaml` sets up the CSMS URL and charge point IDs, and `scenario.yaml` defines a timed test. Plugyard appends each charge point ID to the base URL. Here `CP-1` connects to `ws://localhost:9000/ocpp/CP-1`.

If a charger stays `connecting`, check the WebSocket URL, registration, and the charger log with `plugyard logs CP-1 --tail 20`.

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

These status lines are from a run of Plugyard v0.3.1 against a local test CSMS. The CSMS accepted the tag and returned a transaction ID.

```text
$ plugyard wait CP-1 online
CP-1: online

$ plugyard exec CP-1 plug
$ plugyard exec CP-1 tap 04A1B2C3
$ plugyard wait CP-1 charging
CP-1: connector 1 is Charging

$ plugyard logs CP-1 --tail 20
2026-12-08T12:22:16.491+08:00 CP-1 > [2,"f849e1721152edb2cadfccf4d4e0f3a1","StartTransaction",{"connectorId":1,"idTag":"04A1B2C3","meterStart":0,"timestamp":"2026-12-08T04:22:16.490Z"}]
```

## Run a scenario

The starter scenario plugs in the three EVs, starts charging, faults one charger, clears the fault, and unplugs the EVs. Set the test tag in `scenario.yaml`. Check the plan before running it.

```sh
plugyard scenario validate scenario.yaml
plugyard scenario run scenario.yaml
```

To run the 20-minute scenario in about 20 seconds, shut down the chargers with `plugyard site stop`, then bring them back up with `plugyard site up -d --speed 60`. Wait for all three chargers to reconnect with `plugyard wait 'CP-*' online` before running the scenario.

When you're finished, run `plugyard site down` from the site directory.
