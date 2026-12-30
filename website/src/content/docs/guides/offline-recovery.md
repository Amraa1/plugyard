---
title: Test offline recovery of OCPP chargers
description: Take a charger offline during a charge, end the charge without a connection, and check that your CSMS accepts the late messages.
---

A charger keeps charging when its network fails. It saves what happened and sends it when it is back. This guide checks that your CSMS stores those late messages with the right times and loses no transaction.

## Before you start

- A charger that is online, and a tag that your CSMS accepts. [First charge on the command line](../../quickstart/) creates `CP-1`.
- A short meter interval, so that a sample falls into the outage. Add this to the Chargerfile before you start the charger:

```yaml
settings:
  meterValueSampleInterval: 10s
```

If your CSMS sets the interval itself, wait for as long as it asks. Keep the site at its normal speed, because at a higher speed the outage is shorter than you ask for.

## 1. Start a charge and cut the network

```sh
plugyard exec CP-1 plug
plugyard exec CP-1 tap 04A1B2C3
plugyard wait CP-1 charging
plugyard exec CP-1 offline
```

The charger is still charging. Your CSMS must show it as disconnected now or after its own timeout.

## 2. End the charge without a connection

Wait for at least one meter interval, then unplug and look at what the charger still owes the CSMS.

```sh
plugyard exec CP-1 unplug
plugyard inspect CP-1
```

For OCPP 1.6J the output includes:

```text
Queued for the CSMS
  MeterValues, StopTransaction
```

For OCPP 2.0.1 both are `TransactionEvent`.

## 3. Bring it back

```sh
plugyard exec CP-1 online
plugyard wait CP-1 online
plugyard logs CP-1 --tail 40
```

| Check in the log | OCPP 1.6J | OCPP 2.0.1 |
| --- | --- | --- |
| The late messages | `MeterValues`, then `StopTransaction` | `TransactionEvent` with `Updated`, then `Ended` |
| How to recognize them | The `timestamp` lies in the outage, before the time at the start of the line | The same, and `"offline":true` |
| What ties them together | The `transactionId` that your CSMS gave | The same `transactionId`, and a `seqNo` that goes up without a gap |
| Boot | The charger sends `BootNotification` first | The charger continues without a new boot |

`inspect` must now show `nothing` under `Queued for the CSMS`.

Then check your CSMS:

- The transaction is closed, and there is only one.
- Its end time is the time you unplugged, not the time the charger came back.
- The energy includes what was charged offline.

## If your CSMS does not answer

When the CSMS answers a late message with an error, the charger tries again. By default it makes three attempts. It waits one minute after the first and two minutes after the second, then drops the message. Set `transactionMessageAttempts` and `transactionMessageRetryInterval` in the Chargerfile to test this faster.

## Try a power cut instead

A power cut also ends the charge. The charger reports it when it starts again.

```sh
plugyard exec CP-1 plug
plugyard exec CP-1 tap 04A1B2C3
plugyard wait CP-1 charging
plugyard kill CP-1
plugyard start CP-1
plugyard wait CP-1 online
plugyard logs CP-1 --tail 20
```

The transaction closes with the reason `PowerLoss` and the last meter reading that the charger had saved.

## Clean up

```sh
plugyard exec CP-1 unplug
plugyard stop CP-1
```

To repeat the outage in your tests, use `{ at: 1m, charger: CP-1, do: offline, for: 30s }` in a [scenario](../../scenarios/).
