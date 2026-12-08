# Configure and recover OCPP 2.0.1 transactions

The first OCPP 2.0.1 slice in [issue #49](https://github.com/Amraa1/plugyard/issues/49) uses the adapter boundary from [ADR 0010](0010-one-charger-core-with-an-adapter-per-ocpp-version.md). Its protocol reference is [OCPP 2.0.1 Edition 4 and the published errata](https://openchargealliance.org/my-oca/ocpp/).

## Transaction boundaries

`TxStartPoint` and `TxStopPoint` each default to `PowerPathClosed` and accept `EVConnected`, `Authorized`, `PowerPathClosed`, and `EnergyTransfer`. These points follow facts the charger simulates. `SetVariables` rejects unsupported points. Accepted writes govern the next event, including events in open transactions. For example, after changing `TxStopPoint` from `PowerPathClosed` to `EVConnected`, a stop tap can end energy flow while the transaction stays open until unplug.

## Disconnect and power loss

A network disconnect lets authorized charging continue. A model configured to start on plug without a start tag can also begin charging during a disconnect, using the `NoAuthorization` token type. A new tagged charge requires live CSMS authorization. Queued transaction events replay with `offline: true` when the connection is restored.

Power loss interrupts charging. On recovery, the adapter ends the interrupted transaction at the last saved meter reading and replays pending transaction events in sequence with the original transaction ID. This gives the CSMS the full sequence while keeping the same power-on behavior that ends an interrupted 1.6 transaction. A restored EV stays plugged in and idle. An EV placed by [declared state](0009-declared-state-wins-at-every-power-on.md) counts as a fresh plug-in. CSMS-set availability survives both power loss and reset.

## Remote start and cable lock

When `RequestStartTransaction` omits `evseId`, choose the lowest-numbered eligible EVSE with a plugged-in EV waiting for authorization. If none has an EV waiting, choose the lowest-numbered eligible EVSE and wait for a plug-in there. Reject the request if no EVSE is eligible. A deterministic selection lets a test target the same EVSE on repeated runs.

The connector locks on plug-in and releases when authorization ends or the EV is unplugged. A successful `UnlockConnector` releases the lock with the EV still plugged in. During an authorized transaction, it returns `OngoingAuthorizedTransaction`. The unplug action simulates a physical disconnect even while the connector is locked.

## Chargerfile variables

Chargerfiles use `settings.txStartPoints` and `settings.txStopPoints` to set initial transaction boundaries. For OCPP 2.0.1, `ocppConfig` is a list of native passthrough variables. Each entry has `component`, `variable`, and `value` and can also have `evse`, `connector`, `componentInstance`, and `variableInstance`. Each entry exposes a readable and writable `Actual` value. Reject duplicate addresses and addresses of built-in variables so the Device Model has one source for each value. CSMS writes to variables follow the existing rule that changed configuration persists across restarts.

## Verification

The test suite exercises the adapter against the independent `ocpp-go` CSMS and runs the same `evse:` scenario on 1.6 and 2.0.1 chargers in one site.
