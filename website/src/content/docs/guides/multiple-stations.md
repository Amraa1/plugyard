---
title: Simulate many charging stations at once
description: Describe a site of twenty OCPP chargers in one file, start them together, charge on all of them and find the ones your CSMS refuses.
---

This guide starts 20 chargers of two models and both OCPP versions, and then runs a busy evening on them.

## Before you start

- [Plugyard is installed](../../download/).
- Your CSMS is running. Register `FAST-01` to `FAST-04` and `CITY-01` to `CITY-16` if it only accepts chargers it knows.
- One tag that your CSMS accepts. The examples use `04A1B2C3`.

## 1. Describe the site

Save these three files in an empty folder.

`fast.chargerfile.yaml`:

```yaml
vendor: Acme
model: Fast 150
firmware: "1.0.0"
ocpp: 2.0.1
evses:
  - { id: 1, maxPower: 150kW, connectors: [{ id: 1, type: CCS2 }] }
```

`city.chargerfile.yaml`:

```yaml
vendor: Acme
model: City 22
firmware: "1.0.0"
ocpp: 1.6
connectors:
  - { id: 1, type: Type2, maxPower: 22kW }
```

`site.yaml`:

```yaml
name: depot
connectRate: 10
csms:
  url: ws://localhost:9000/ocpp
evs:
  van: { battery: 75kWh, maxPower: 11kW, soc: 30% }
chargers:
  fast:
    model: ./fast.chargerfile.yaml
    count: 4
    id: "FAST-{n:02}"
  city:
    model: ./city.chargerfile.yaml
    count: 16
    id: "CITY-{n:02}"
```

`{n:02}` counts up from `01`. `connectRate: 10` lets at most ten chargers connect per second. Leave it out to connect them all at once, as after a power cut in a whole street. If one version uses another address, give that group its own `csms`, as in [Run a mixed-version site](../../sites-and-chargers/ocpp-201/#run-a-mixed-version-site).

## 2. Check it and start it

```sh
plugyard site validate
plugyard site up -d
plugyard wait 'FAST-*' online -s depot
plugyard wait 'CITY-*' online -s depot
```

`validate` lists the chargers before any of them connects:

```text
Site depot is valid: 20 chargers, CSMS ws://localhost:9000/ocpp
  fast  4 chargers   FAST-01 to FAST-04  Acme Fast 150
  city  16 chargers  CITY-01 to CITY-16  Acme City 22
EV presets: van
```

## 3. Find a charger that was refused

`wait` names the chargers that did not get online:

```text
CITY-02: connecting, not online, after 30s
```

```sh
plugyard ps -s depot
plugyard inspect CITY-02
```

`Boot      Rejected` in the answer means that your CSMS was reached and refused the charger. Register its ID and run `plugyard restart CITY-02`. If there is no boot answer, check the address and the log with `plugyard logs CITY-02 --tail 20`.

## 4. Run a busy evening

Save this as `evening.yaml`. Every city charger gets a van. During the charge, `CITY-05` loses its power for a minute.

```yaml
name: evening
steps:
  - { at: 0s,  charger: "CITY-*", do: plug, ev: van }
  - { at: 10s, charger: "CITY-*", do: tap, tag: 04A1B2C3 }
  - { at: 2m,  charger: CITY-05, do: kill }
  - { at: 3m,  charger: CITY-05, do: start }
  - { at: 5m,  charger: "CITY-*", do: unplug }
```

```sh
plugyard scenario validate evening.yaml -s depot
plugyard scenario run evening.yaml -s depot
```

`validate` shows how many chargers each step reaches. `run` prints the result of every charger and step, and exits with `1` if an action failed. The message `the charger is offline, so the tag cannot be authorized` belongs to a charger that your CSMS has not accepted.

## 5. Check the result

- Your CSMS has 16 transactions, one for each city charger, and all of them are closed.
- The transaction of `CITY-05` has the reason `PowerLoss`. The charger sends it when its power is back.
- The four fast chargers have none.

```sh
plugyard logs CITY-05 --tail 30
```

## Clean up

```sh
plugyard site down -s depot
```

This ends open transactions, takes the chargers off the list and keeps their data. Run `plugyard site up -d` in the folder to bring them back.

If you need hundreds of chargers, raise `count`. For the limits on Linux and macOS, see the [reference](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md).
