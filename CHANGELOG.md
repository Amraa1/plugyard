# Changelog

## Unreleased (v1.1.0)

- `plugyard info` displays OCPP versions with their shared JSON-over-WebSocket transport, local API status, and warnings for network-facing listeners. JSON adds API status and warnings while preserving the existing OCPP values.
- Root and API help describe what Plugyard does and how to use the HTTP API.
- `plugyard agents guide` prints the same bundled guide as `plugyard agents`. Use `agents skills` to install the skill and `agents mcp` for connection instructions.
- `start`, `stop`, `restart`, `kill`, and `rm` accept multiple charger IDs, names, or patterns. The corresponding `charger` commands accept the same selectors.
- `sites`, `site list`, and `site ls` list the same sites. Their help lists all three command paths.
- `stats` prints the total after the charger rows in both table views.

## v1.0.0

Plugyard now simulates OCPP 1.6J and 2.0.1 chargers in the same site. The starter site uses OCPP 1.6J. Set `ocpp: 2.0.1` in a Chargerfile to use the other protocol. Plugyard has been tested against the CSMS on our [Nexus Net Zero platform](https://www.net-zero.mn/).

### OCPP 2.0.1

- Simulate boot, authorization, charging, metering, and remote control. Exercise the Device Model, scheduled availability, and transaction recovery after a disconnect or power cut.
- Apply and inspect smart charging profiles, including limits that pause and resume charging.
- Simulate firmware updates and signature outcomes. Upload charger diagnostics with `GetLog`.

See the [protocol reference](docs/SPEC.md#ocpp-201) for supported messages and behavior.

### Upgrading from 0.3.x

Stop running sites before replacing the executable or image. Review the configuration and output changes below, then start your sites again. The [release example](examples/docker) includes a compatible Chargerfile and Compose file.

- Actions without an address use the whole charger for `fault`, `clear`, `offline`, `online`, `reboot` and `fail`. Previously, an unaddressed `fault` or `clear` selected connector 1. Driver actions use the sole EVSE or require an address. OCPP 1.6 still accepts native connector numbers, including connector 0 for charger-wide faults.
- Chargerfiles can group several connectors under one EVSE. OCPP 1.6 sees those connectors numbered across the charger. One connector per EVSE can charge at a time.
- CLI, API and MCP readings use plugyard states and core addresses. JSON puts native connector addresses and statuses under `ocpp`. Charger-wide faults and unavailability have separate fields. Update scripts consuming these readings in place.
- Replace `config:` in Chargerfiles and site files with `settings:` for plugyard settings and `ocppConfig:` for writable native keys. Use durations such as `30s` in `settings:`. Existing SQLite saved state is migrated when opened.
- Faults accept plugyard kinds and native OCPP 1.6 codes. Reader failures, weak signal, local-list conflicts and reset failures keep charging by default. Override the default with `--stops-charging`, `--keeps-charging` or `stopsCharging` in YAML and JSON.
- Tags accept an optional type, which defaults to ISO14443. OCPP 1.6 continues to send the identifier alone.
