---
title: OCPP 1.6J charger setup
description: Define an OCPP 1.6J charger model, connect a standalone charger, and run a site against your CSMS.
---

You’ll need an OCPP 1.6J CSMS. Replace `ws://localhost:9000/ocpp` with its base WebSocket URL, and have a test tag it accepts. Register the charge point IDs in each example if your CSMS requires registration. Plugyard appends each ID to the base URL, so `FAST-16` connects to `ws://localhost:9000/ocpp/FAST-16` in the standalone example.

## Define a charger model

Save this as `fast-16.chargerfile.yaml`. A **Chargerfile** defines the model. Each **charger** created from it has its own charge point ID and CSMS connection. The `connectors` shorthand below gives this model one EVSE with one CCS2 connector rated at 50 kW.

```yaml
vendor: Acme
model: FastOne 50
firmware: "1.0.0"
ocpp: 1.6
connectors:
  - { id: 1, type: CCS2, maxPower: 50kW }
```

## Run a standalone charger

Run these commands in the directory containing the Chargerfile. Use your accepted tag in place of `04A1B2C3`.

```sh
plugyard run fast-16.chargerfile.yaml --csms ws://localhost:9000/ocpp --id FAST-16 -d
plugyard wait FAST-16 online
plugyard exec FAST-16 plug
plugyard exec FAST-16 tap 04A1B2C3
plugyard wait FAST-16 charging
plugyard exec FAST-16 unplug
plugyard logs FAST-16 --tail 30
plugyard stop FAST-16
```

Look for `Authorize`, `StartTransaction`, and `StopTransaction` in the log. The CSMS returns a transaction ID in its `StartTransaction` response. The charger uses that ID in `StopTransaction`.

`-d` runs the charger in the background. Plugyard creates an implicit one-charger site named `FAST-16`. After `stop`, use `plugyard start FAST-16` to bring the charger back from saved state.

## Run a site

Save this as `site.yaml` next to the Chargerfile. The `fast` entry uses the same model twice. Its ID template produces `DEPOT-01` and `DEPOT-02`. Plugyard resolves `model` paths relative to `site.yaml`.

```yaml
name: depot-16
csms:
  url: ws://localhost:9000/ocpp
chargers:
  fast:
    model: ./fast-16.chargerfile.yaml
    count: 2
    id: "DEPOT-{n:02}"
```

```sh
plugyard site validate
plugyard site up -d
plugyard wait 'DEPOT-*' online -s depot-16
plugyard ps -s depot-16
```

`site validate` checks the files and prints the charge point IDs. `site up -d` reads the files and starts the chargers in the background. Run `plugyard site stop` to power them off and `plugyard site start` to resume with the saved charger configuration. To apply edits to the files, stop the site and use `plugyard site up -d` again. When you’re finished, `plugyard site down` takes the chargers off the charger list and keeps their saved state. Use `site up` to bring a downed site back.

To run a charge on many chargers at once, follow [Simulate many charging stations](../../guides/multiple-stations/). For more examples, see [Run a mixed-version site](../ocpp-201/#run-a-mixed-version-site), the [site file reference](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#6-site-file), and the [OCPP feature comparison](../../ocpp-features/).
