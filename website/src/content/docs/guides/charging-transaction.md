---
title: Test a charging transaction from start to end
description: Drive an accepted tag, a refused tag and a finished charge against your CSMS, and check the OCPP 1.6J or 2.0.1 messages of each step.
---

This guide checks that your CSMS accepts the right tag, refuses the wrong one, and closes the transaction with the right energy.

## Before you start

- A charger that is online. [First charge on the command line](../../quickstart/) creates `CP-1` for OCPP 1.6J, and the [OCPP 2.0.1 setup](../../sites-and-chargers/ocpp-201/) creates `FAST-201`.
- One tag your CSMS accepts and one it refuses. The examples use `04A1B2C3` and `BADTAG`.

Replace `CP-1` with your charger's ID. If the charger has several EVSEs, add `--evse 1`.

## 1. Present a tag that must be refused

```sh
plugyard exec CP-1 plug
plugyard exec CP-1 tap BADTAG
```

An OCPP 1.6J charger reports the refusal like this:

```text
CP-1  connector 1  ok  tag rejected by the CSMS (Invalid)
```

An OCPP 2.0.1 charger reports it as a failed action:

```text
FAST-201  connector 1  failed  the CSMS refused the tag: Invalid
```

In a script, check the state of the charger and not the exit code of `tap`. The exit code is `0` for the first and `1` for the second. In both cases no transaction starts.

If the charger does start charging, your CSMS accepted the tag.

## 2. Present a tag that must be accepted

```sh
plugyard exec CP-1 tap 04A1B2C3
plugyard wait CP-1 charging
```

`wait` exits with `0` when the connector charges, and with `1` after 30 seconds if it does not. Use `--timeout` for a longer wait.

## 3. End the charge

Leave the EV charging long enough for a meter sample. The interval is 60 seconds unless your CSMS or the Chargerfile sets another one. Then unplug and read the log.

```sh
plugyard exec CP-1 unplug
plugyard logs CP-1 --tail 40
```

## 4. Check the messages

In the log, `>` is a message to the CSMS and `<` is a message from it.

| Step | OCPP 1.6J | OCPP 2.0.1 |
| --- | --- | --- |
| Plug in | `StatusNotification`, `Preparing` | `StatusNotification`, `Occupied` |
| Tag refused | `Authorize`, answered with a status such as `Invalid` | `Authorize`, answered with a status such as `Invalid` |
| Tag accepted | `Authorize`, answered with `Accepted` | `Authorize`, answered with `Accepted` |
| Charge starts | `StartTransaction`. The CSMS answers with a `transactionId`. | `TransactionEvent`, `Started`. The charger chose the `transactionId`. |
| While charging | `MeterValues` | `TransactionEvent`, `Updated` |
| Unplug | `StopTransaction`, reason `EVDisconnected` | `TransactionEvent`, `Ended`, stopped reason `EVDisconnected` |

Then compare with your CSMS:

- It has one transaction for this charge, with the accepted tag. The refused tag left none.
- The transaction is closed.
- For OCPP 1.6J, its energy is `meterStop` minus `meterStart`, in Wh. For OCPP 2.0.1, it is the difference between the energy registers in `Ended` and `Started`.

## Start and stop from the CSMS

Plug in an EV without presenting a tag, and then start the charge from your CSMS. It sends `RemoteStartTransaction` for OCPP 1.6J or `RequestStartTransaction` for OCPP 2.0.1.

```sh
plugyard exec CP-1 plug
plugyard wait CP-1 charging --timeout 2m
```

Stop it from the CSMS too, and check that the charger answers `Accepted` and closes the transaction.

## Clean up

```sh
plugyard exec CP-1 unplug
plugyard stop CP-1
```

`stop` powers the charger off and keeps its data. To run these steps after every change, write them as a [scenario](../../scenarios/).
