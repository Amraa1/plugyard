---
title: Write OCPP test scenarios in YAML
description: Write, validate, and run timed charger actions with Plugyard. Find accepted fields, values, and examples.
---

A scenario is a YAML file with a `name` and a list of `steps`. Each step says when to act, which chargers to target, and what action to take.

## Charge an EV

Save this as `scenario.yaml`. Use an online charger with a free outlet and a tag your CSMS accepts. The example assumes the charger starts on a tap. Replace `CP-1` with your charge point ID and `04A1B2C3` with your tag.

```yaml
name: first-charge
steps:
  - at: 0s
    charger: "CP-1"
    do: plug
    evse: 1
    soc: 20%
  - at: 5s
    charger: "CP-1"
    do: tap
    evse: 1
    tag: "04A1B2C3"
  - at: 2m
    charger: "CP-1"
    do: unplug
    evse: 1
```

```sh
plugyard scenario validate scenario.yaml -s depot
plugyard scenario run scenario.yaml -s depot
```

Use the name of your running site in place of `depot`. `--site` is the long form of `-s`. With exactly one running site, you can omit it. When you start a standalone charger with `plugyard run`, its charge point ID is also the name of its implicit one-charger site. For example, use `-s CP-1` for a standalone charger with charge point ID `CP-1`.

`validate` checks the file and prints its timeline and actions. When it can check a site's inventory, it shows the number of matches and warns about selectors with no matches. Runtime results depend on which chargers are powered on, which outlets are available, and how the CSMS responds.

To try one step or a range while editing the file, run the corresponding command. These execute actions against the running site.

```sh
plugyard scenario run scenario.yaml -s depot --step 2
plugyard scenario run scenario.yaml -s depot --from 2 --to 3
```

The selected step or range starts immediately. A range preserves the delays between its steps.

## Follow and cancel runs

The site carries out the run, so it does not depend on your terminal. Press Ctrl+C in `scenario run` to cancel the run. If you close the terminal, the run continues. To start a run without waiting for it, add `-d`.

```sh
plugyard scenario run scenario.yaml -s depot -d
plugyard scenario ps
plugyard scenario attach 3f9a2c1b
plugyard scenario cancel 3f9a2c1b
```

Use the run ID that `scenario ps` shows. `attach` prints what the run has done so far and follows it. Pressing Ctrl+C there leaves the run active. `cancel` skips the remaining steps and does not undo actions already sent. A run ends when its site stops. `scenario ps -a` also lists the last 20 runs that ended in each running site.

## Target chargers and set timing

| Field | Accepted values |
| --- | --- |
| `at` | A nonnegative duration from the start, such as `0s`, `30s`, `2m`, or `1h30m`. Write steps in time order. Steps with equal times run in file order. |
| `charger` | A charge point ID, a charger name, or a glob such as `"FAST-*"`. An exact selector must identify a single eligible charger in the site. A glob can match either field. Use `"*"` for every eligible charger in the site. Quote globs and numeric-looking IDs. |
| `do` | One of the actions in the table below. Use lowercase names. |

Ordinary actions target powered-on chargers, which can include chargers whose connection is offline. Power actions can target stopped chargers. To run the same sequence on several chargers, use the same glob in each step. To stagger transactions, use individual charger IDs and give each charger different `at` times.

Both `at` and `offline.for` use scenario time. At site speed `60`, a step at `2m` runs after two real seconds, and an outage of `1m` lasts one real second. `scenario run --speed 1` makes the scenario's times pass in real time. Use real-time outages long enough to include a sample interval when testing replay of periodic meter data.

## Action reference

| `do` | What it does | Fields besides `at`, `charger`, and `do` |
| --- | --- | --- |
| `plug` | Plug in an EV. | `evse`, `connector`, `ev`, `battery`, `soc`, `maxPower`, `targetSoc`, `curve` |
| `tap` | Present a tag, for example to start charging on a tap-start charger. | `tag` required. `type`, `evse`, `connector` optional. |
| `unplug` | Remove the EV and trigger the charger's transaction transition. | `evse`, `connector` |
| `stop-transaction` | Request a transaction stop. | `evse`, `connector` |
| `unlock` | Unlock the connector. | `evse`, `connector` |
| `fault` | Raise a fault. | Either `kind` or legacy `code` is required. `evse`, `connector`, `stopsCharging`, `info`, `vendorCode` optional. |
| `clear` | Clear a fault. | `evse`, `connector` |
| `offline` | Drop the WebSocket connection. | Optional `for`, a positive duration such as `30s`. Omit it to stay offline until an `online` action. |
| `online` | Restore networking after an `offline` action. | — |
| `reboot` | Reboot the charger. | — |
| `fail` | Fail the next matching firmware or diagnostics operation. | `step` required. Use `download`, `install`, `upload`, or `signature` (OCPP 2.0.1). |
| `start` | Power on a defined charger. | — |
| `stop` | Power off gracefully. | — |
| `restart` | Power off gracefully and start again. | — |
| `kill` | Simulate sudden power loss. | — |

### Choose an EVSE and connector

Use positive integers for `evse` and `connector`. For example, `evse: 1` targets the first EVSE. Add `connector` to pick a specific outlet within that EVSE. On an OCPP 1.6 charger, `connector` by itself uses the protocol's native connector number. If the charger has one EVSE, ordinary connector actions can omit the address. For `fault` and `clear`, omit the address to act on the whole charger. The legacy OCPP 1.6 spelling for that address is `connector: 0` without `evse`.

### Set EV parameters

The built-in EV starts with a 60 kWh battery at 20%, a target of 100%, and the standard charge curve. Without an EV power cap, the connector's limit applies. Plugyard applies the charger's preset, then the named `ev` preset if supplied, then the individual fields on the step.

| Field | Accepted values |
| --- | --- |
| `ev` | A preset name from `evs` in the site file. |
| `battery` | Positive energy with `Wh`, `kWh`, or `MWh`, such as `60kWh`. |
| `soc` | Starting charge from 0 to 100, such as `20%` or `20`. |
| `maxPower` | Positive power with `W`, `kW`, or `MW`, such as `11kW`. |
| `targetSoc` | Charge above 0 and up to 100, such as `80%`. |
| `curve` | `standard` or `dc-fast`. Define custom curves in a site EV preset. |

### Present a tag

Supply a nonempty `tag` of at most 20 bytes. Quote numeric-looking tags, for example `"001234"`. `type` defaults to `ISO14443`. The parser accepts `Central`, `DirectPayment`, `eMAID`, `EVCCID`, `ISO14443`, `ISO15693`, `KeyCode`, `Local`, `MacAddress`, `NoAuthorization`, and `VIN`. For a tagged tap with the current OCPP 2.0.1 adapter, use `Central`, `eMAID`, `ISO14443`, `ISO15693`, `KeyCode`, `Local`, or `MacAddress`. OCPP 1.6 sends the tag without a type. The CSMS determines whether a presented tag is accepted.

### Raise a fault

Use a portable `kind` such as `ground-failure` or `weak-signal`. Valid kinds are `ground-failure`, `over-current`, `over-voltage`, `under-voltage`, `high-temperature`, `connector-lock-failure`, `ev-communication-error`, `power-switch-failure`, `power-meter-failure`, `internal-error`, `reader-failure`, `weak-signal`, `local-list-conflict`, `reset-failure`, and `other`. Legacy files can use a native spelling such as `code: GroundFailure`.

`stopsCharging` accepts `true` or `false`. By default `reader-failure`, `weak-signal`, `local-list-conflict`, and `reset-failure` leave charging running. The other kinds stop it. `info` and `vendorCode` each take up to 50 bytes of text.

For a longer example that combines charging, a fault, a network outage, and a power cut, see [the example scenario in the repository](https://github.com/Amraa1/plugyard/blob/main/examples/scenario.yaml).
