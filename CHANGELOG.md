# Changelog

## Unreleased

- Actions without an address use the whole charger for `fault`, `clear`, `offline`, `online`, `reboot` and `fail`. Previously, an unaddressed `fault` or `clear` selected connector 1. Driver actions use the sole EVSE or require an address. OCPP 1.6 still accepts native connector numbers, including connector 0 for charger-wide faults.
- Chargerfiles can group several connectors under one EVSE. OCPP 1.6 sees those connectors numbered across the charger. One connector per EVSE can charge at a time.
- CLI, API and MCP readings use plugyard states and core addresses. JSON puts native connector addresses and statuses under `ocpp`. Charger-wide faults and unavailability have separate fields. Update scripts consuming these readings in place.
- Replace `config:` in Chargerfiles and site files with `settings:` for plugyard settings and `ocppConfig:` for writable native keys. Use durations such as `30s` in `settings:`. Existing SQLite saved state is migrated when opened.
- Faults accept plugyard kinds and native OCPP 1.6 codes. Reader failures, weak signal, local-list conflicts and reset failures keep charging by default. Override the default with `--stops-charging`, `--keeps-charging` or `stopsCharging` in YAML and JSON.
- Tags accept an optional type, which defaults to ISO14443. OCPP 1.6 continues to send the identifier alone.
