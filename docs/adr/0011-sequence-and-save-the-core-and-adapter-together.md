# Sequence and save the core and adapter together

[ADR 0010](0010-one-charger-core-with-an-adapter-per-ocpp-version.md) gives the core the charger's facts and gives each OCPP adapter the decisions about what to tell the CSMS. Issue #48 makes the split while preserving the behavior of the OCPP 1.6 charger.

The core and adapter serialize fact changes, transaction decisions, and the effects they queue. They release that serialization before sending to or waiting for the CSMS, then check the relevant facts again when applying the reply. This preserves message order and action results while allowing an EV to be unplugged during a pending authorization or transaction start.

Tag acceptance, an open transaction, and energy flow are independent facts. The 1.6 adapter preserves the existing combinations and transaction rules. When the CSMS asks to unlock a connector, the 1.6 adapter preserves the existing result: it ends any active transaction and leaves the EV plugged in. Lock and relock rules belong to the feature that introduces them.

Each save commits portable charger facts and a version-tagged recovery record for the adapter together. The 1.6 adapter keeps native transaction IDs and queued messages in its record. On recovery, it can send a queued start and use the CSMS's reply to identify the transaction in the stop that follows. An adapter can replay only a record for its own version.

SQLite upgrades the saved state when it opens a site. It applies the existing v1-to-v2 migration first when needed, then converts the v2 records and commits the new schema version in the same transaction as the converted records. After an upgrade, a charger can recover its queued messages in the original order and report interrupted transactions using the last saved meter reading.

The 1.6 adapter validates incoming charging profiles, owns their native IDs, and translates them into schedules the core can evaluate. The core applies the schedules and shares power across connectors. The adapter uses the same calculation when it answers `GetCompositeSchedule`.

One explicit registration per supported version serves Chargerfile validation, runtime selection, stopped-charger readings, and supported-version reporting. The model's `ocpp` field selects the adapter, with 1.6 as the default and `1.6J` accepted as an alias. The 1.6 adapter numbers connectors across the charger for the CSMS even when multiple connectors belong to one EVSE. It supplies native addresses, statuses, and other readings in the existing shape for the CLI, API, and MCP tools, including when a charger is stopped.

Production code imports `internal/ocpp/v16` only inside the 1.6 adapter. Tests that exercise the 1.6 wire protocol may import it directly. The independent conformance tests and existing behavior assertions stay in place.
