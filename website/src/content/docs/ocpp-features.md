---
title: OCPP 1.6J and 2.0.1 feature comparison
description: Compare the OCPP 1.6J and 2.0.1 behavior Plugyard simulates and choose a version for your CSMS tests.
---

Choose a guide to run an [OCPP 1.6J charger](../sites-and-chargers/ocpp-16/) or an [OCPP 2.0.1 charger](../sites-and-chargers/ocpp-201/). Each charger speaks the version in its Chargerfile. A single site can include models that speak either version.

| What to test | OCPP 1.6J | OCPP 2.0.1 |
| --- | --- | --- |
| Connect and boot | WebSocket, `BootNotification` and `Heartbeat`. Plugyard requests `ocpp1.6` and can continue if the server omits the subprotocol. | WebSocket, `BootNotification` and `Heartbeat`. The CSMS must select `ocpp2.0.1`. |
| Address a connector | Native OCPP messages use one `connectorId` across the charger. Plugyard flattens its EVSEs into those numbers. | Native OCPP messages address an EVSE and a connector within it. Different EVSEs can each have a connector `1`. |
| Authorize a tag | `Authorize` sends an `idTag` up to 20 characters. The CSMS answers for new tags online. Offline authorization depends on the cache and offline authorization settings. | `Authorize` sends a typed `idToken` up to 36 characters. A new tagged transaction uses live authorization. A model configured to start on plug-in without a tag can use `NoAuthorization` while offline. |
| Start and end a transaction | `StartTransaction` and `StopTransaction`, using the transaction ID assigned by the CSMS. | `TransactionEvent` with `Started`, `Updated`, and `Ended`, using a string transaction ID assigned by the charger. Start and stop points are configurable. |
| Read meter samples | Periodic `MeterValues`. `StopTransaction` can include start and end samples in `transactionData`. | Transaction samples are carried in `TransactionEvent`. Clock-aligned samples can be reported separately through `MeterValues`. |
| [Recover from a network outage](../guides/offline-recovery/) | Transactions can continue offline. On reconnect the charger replays queued transaction messages, including periodic `MeterValues`. | Transactions can continue offline. On reconnect the charger replays queued `TransactionEvent` messages with the same transaction ID. Events generated offline carry `offline: true`. |
| Send remote actions | `RemoteStartTransaction` and `RemoteStopTransaction`, plus reset, unlock, triggers, and availability changes. | `RequestStartTransaction` and `RequestStopTransaction`, plus reset, unlock, triggers, and availability changes. |
| Query or change charger settings | `GetConfiguration` and `ChangeConfiguration`. Plugyard settings affect simulation; extra configured keys can be read and changed. | Device Model reports, `GetVariables`, and `SetVariables`. Mapped settings affect simulation; passthrough variables are readable and writable without affecting it. |
| Observe state and faults | `StatusNotification` reports native connector status and fault error codes. | `StatusNotification` reports native connector status, `NotifyEvent` reports faults, and `TransactionEvent` can report charging state. |
| [Apply charging profiles](../guides/smart-charging/) | CSMS-provided profiles, power and current limits, and `GetCompositeSchedule`. | CSMS-provided profiles with one W or A schedule per profile, plus `GetChargingProfiles` and `GetCompositeSchedule`. |
| Exercise a firmware update | `UpdateFirmware` simulates download and installation and reports progress through `FirmwareStatusNotification`. | `UpdateFirmware` simulates download, installation, and signature verification. Status notifications carry the request ID. |
| Collect diagnostics | `GetDiagnostics` uploads the charger's log and reports progress with `DiagnosticsStatusNotification`. | `GetLog` uploads `DiagnosticsLog` and reports progress with `LogStatusNotification`. Plugyard rejects `SecurityLog`. |

Both versions support TLS with HTTP Basic Auth. A simulated power cut ends an interrupted transaction after restart at the last saved meter reading. Charging profiles constrain a charger or a transaction. Site-wide power limits, reservations, local authorization list management, client certificate authentication, and ISO 15118 Plug & Charge are outside the supported simulation. [Protocol and behavior reference](https://github.com/Amraa1/plugyard/blob/main/docs/SPEC.md#8-charger-behavior)
