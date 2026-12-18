---
title: OCPP 2.0.1 charger setup
description: Connect an OCPP 2.0.1 charger, run a transaction on a specific EVSE, and configure a mixed-version site.
---

You’ll need a CSMS that selects `ocpp2.0.1` during the WebSocket handshake. Replace `ws://localhost:9001/ocpp` with its base WebSocket URL, and have a test tag it accepts. Register the charge point IDs in each example if your CSMS requires registration. Plugyard appends each ID to the URL.

## Define a charger model

Save this as `fast-201.chargerfile.yaml`. The Chargerfile defines a model with two EVSEs. Each EVSE has its own connector `1`. The ten-second metering interval makes it easy to see a periodic meter sample during the transaction.

```yaml
vendor: Acme
model: FastTwo 50
firmware: "1.0.0"
ocpp: 2.0.1
evses:
  - id: 1
    maxPower: 50kW
    connectors: [{ id: 1, type: CCS2 }]
  - id: 2
    maxPower: 50kW
    connectors: [{ id: 1, type: CCS2 }]
settings:
  meterValueSampleInterval: 10s
```

## Run a standalone charger

```sh
plugyard run fast-201.chargerfile.yaml --csms ws://localhost:9001/ocpp --id FAST-201 -d
plugyard wait FAST-201 online
```

`-d` runs the charger in the background in an implicit one-charger site named `FAST-201`. For security profile 2, use the `wss://` endpoint and set `PLUGYARD_CSMS_PASSWORD` in the terminal before running the command. Plugyard uses the charge point ID as the HTTP Basic Auth username. For a site, add `password: ${PLUGYARD_CSMS_PASSWORD}` under `csms` in `site.yaml` and set the environment variable before starting the site.

## Run a transaction on EVSE 2

Use `--evse 2 --connector 1` to select connector `1` on EVSE `2`. Use your accepted tag in place of `04A1B2C3`. The default tag type is `ISO14443`.

```sh
plugyard exec FAST-201 plug --evse 2 --connector 1
plugyard exec FAST-201 tap 04A1B2C3 --evse 2 --connector 1
plugyard wait FAST-201 charging --evse 2 --connector 1
```

Leave the EV charging for at least one meter interval (ten seconds with the settings above), then unplug and read the log.

```sh
plugyard exec FAST-201 unplug --evse 2 --connector 1
plugyard logs FAST-201 --tail 40
plugyard stop FAST-201
```

Follow the outgoing `TransactionEvent` messages by `transactionInfo.transactionId`. The charger creates that ID. `Started` opens the transaction and identifies the EVSE and connector. `Updated` can report a charging-state change or a meter sample. `Ended` closes the same transaction. The `seqNo` field gives the event order for the transaction.

With the default `PowerPathClosed` boundaries, the transaction starts once the EV is plugged in and authorized, and unplugging ends it. The CSMS can change the boundaries through `TxCtrlr` variables. For example, `EVConnected` as the start point lets Plugyard send `Started` at plug-in, before the tag is presented. [Transaction settings](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#ocpp-201)

## Run a site

Save this as `site.yaml` next to the Chargerfile. It creates `MODERN-01` and `MODERN-02` from the same model. Both chargers use `csms.url`, and each opens its own connection. `model` is relative to the site file.

```yaml
name: depot-201
csms:
  url: ws://localhost:9001/ocpp
chargers:
  fast:
    model: ./fast-201.chargerfile.yaml
    count: 2
    id: "MODERN-{n:02}"
```

```sh
plugyard site validate
plugyard site up -d
plugyard wait 'MODERN-*' online -s depot-201
plugyard ps -s depot-201
```

`site validate` checks the files and prints the charge point IDs. Use `plugyard site stop` to power off the chargers and `plugyard site start` to resume with the saved charger configuration. After editing the files, use `plugyard site up -d` on the stopped site to apply the changes. Run `plugyard site down` when you’re finished. It removes the chargers from the charger list and preserves their saved state. Use `site up` to bring a downed site back.

## Run a mixed-version site

Put `fast-201.chargerfile.yaml` and the `fast-16.chargerfile.yaml` from the [OCPP 1.6J guide](../ocpp-16/#define-a-charger-model) in a new directory. Save this `site.yaml` beside them. It starts two OCPP 1.6J chargers and one OCPP 2.0.1 charger.

```yaml
name: depot-mixed
csms:
  url: ws://localhost:9000/ocpp
chargers:
  legacy:
    model: ./fast-16.chargerfile.yaml
    count: 2
    id: "MIXED-16-{n:02}"
  modern:
    model: ./fast-201.chargerfile.yaml
    id: MIXED-201
    csms:
      url: ws://localhost:9001/ocpp
```

The `modern` entry overrides the site’s `csms.url`. If your CSMS serves both versions at one endpoint, use that URL for the site and omit the `modern.csms` block. If registration is required, register `MIXED-16-01`, `MIXED-16-02`, and `MIXED-201` for their respective versions.

```sh
plugyard site validate
plugyard site up -d
plugyard wait 'MIXED-*' online -s depot-mixed
plugyard ps -s depot-mixed
plugyard site down
```

You can target both versions in a [scenario](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#10-scenarios) using `evse` and `connector`. See the [OCPP feature comparison](../../ocpp-features/) for the messages and limits of each version.
