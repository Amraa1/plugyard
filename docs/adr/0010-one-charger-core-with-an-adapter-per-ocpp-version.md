# One charger core, with an adapter per OCPP version

A charger is simulated by one core that knows nothing of OCPP versions: its EVSEs and connectors, the EV, transactions, tags, faults, settings, charging profiles and saved state. Each OCPP version the charger speaks has an adapter that turns what happens in the core into that version's messages and turns the CSMS's messages into changes to the core. The command line, the API, the MCP tools, scenarios, Chargerfiles and site files speak only to the core, in plugyard's own terms.

[ADR 0011](0011-sequence-and-save-the-core-and-adapter-together.md) records how issue #48 applies this design while preserving OCPP 1.6 behavior.

[ADR 0012](0012-recover-ocpp-201-transactions-after-power-loss.md) records the recovery and Device Model decisions for issue #49.

[ADR 0013](0013-share-smart-charging-across-ocpp-versions.md) records the charging profile and power-sharing decisions for issue #50.

[ADR 0016](0016-simulate-firmware-and-upload-charger-diagnostics.md) records the firmware and diagnostics decisions for issue #51.

We chose this to keep what a user writes and types the same whichever version a charger speaks, and to keep it stable once v1.0.0 is released. A Chargerfile, a site file, a scenario, a script calling the API or an agent using the tools should not change when a model moves from 1.6 to 2.0.1, and should not change again when 2.1 arrives. Before v1.0.0, while plugyard is in beta, the existing interface may change once to get there; afterwards it should not have to.

## What plugyard's terms have to cover

Only what a person or a program does to a charger from outside, such as plugging in an EV, presenting a tag, raising a fault or taking the charger offline, and what they read from it. What the CSMS does to a charger, from changing a setting to setting a charging profile or reserving an EVSE, is answered by the core and the version's adapter. It reaches the interface only as something that can be read afterwards. Full coverage of each OCPP version is therefore the adapters' job. Plugyard's own terms only have to cover the physical world around a charger and what can be read from one.

## The core holds facts, not statuses

The core keeps independent facts at each level: whether the charger is powered and connected, whether an EVSE or connector is available, whether a cable is plugged in and locked, whether a tag has been accepted, whether a transaction is running, whether energy is flowing and, if not, who is holding it back, and what faults are raised. It keeps no OCPP status. Each adapter works out its version's statuses and messages from those facts. 1.6 `Finishing` and 2.0.1 `Occupied` are both read from the same facts; neither is stored.

A single status kept by the core was the alternative. It was turned down because any such status is one version's way of dividing up the same moments: 1.6 `Preparing` and 2.0.1 `Available`/`Occupied` draw their lines in different places, and 2.1 adds more. A fact one version needs, such as whether the last transaction ended while the cable was still plugged in, is kept in the core even when other versions ignore it.

The core does not decide when a transaction starts or ends. The adapter does, from the facts and its version's rules: 1.6 has one fixed rule, while in 2.0.1 the CSMS can change the rule through `TxStartPoint` and `TxStopPoint`. The adapter records the transaction back in the core so that it can be read. Plugyard's own state, as `ps` and `wait` show it, is worked out from the facts in the same way as a version's status, so it reads the same for every version.

## Each version names places in its own way

OCPP 1.6 has no EVSE: a connector there is both the outlet and what runs one transaction. The core treats a 1.6 charger as having one EVSE per connector. An EVSE with two cables is shown to the CSMS as two 1.6 connectors, numbered across the charger, which never charge at the same time.

Each adapter reads the address someone types its own way, so that a 1.6 user never has to learn about EVSEs:

- With no address, an action is for the whole charger.
- `--connector N` on a 1.6 charger is the native connector N, and `--connector 0` is the whole charger. On a 2.0.1 charger it is connector N of the only EVSE.
- `--evse N` works on every version. On 1.6 it means the same as `--connector N`. The help is the same for every version, so it shows `--evse` too: a 2.0.1 charger with several EVSEs cannot be addressed without it. It is the address to use in a scenario or an API call meant for a site that mixes versions.
- An address the version cannot express is refused with a message in that version's terms.

Readings in text use the version's own words. Readings in JSON always give `evse` and `connector` as the core counts them, and put the version's own address and status beside them under `ocpp`, so that a script reads the same fields from every charger.

## Considered options

- **A separate charger for each version behind a shared interface.** Less to rework now. But the behaviour that has nothing to do with the protocol, such as the EV, renewal, declared state and speed, would be written once per version, and every later feature written again for each.
- **A core that speaks 2.0.1, translated down to 1.6.** One model fewer. But 2.0.1 terms would leak into the interface, and 2.1 would bring the same question back.
- **Show each version's own terms to the user.** Most faithful to the protocol, and no mapping to maintain. But a site that mixes versions would need different commands, conditions and states per charger, and every interface would change with every new version.

## Consequences

- **Today's interface changes once, before v1.0.0.** Code outside the charger stops using 1.6 types, and terms such as `--connector 0` for the whole charger, 1.6 connector statuses and 1.6 configuration key names give way to plugyard's own.
- **Each version's own names are still visible where they help debugging.** The logged OCPP messages are unchanged, and a reading of a charger can show the native status beside plugyard's.
- **Something only one version has is still given a plugyard term**, or is left to that version's adapter when it never reaches the interface. Asking a charger for something its version cannot carry, such as a tag longer than 1.6 allows, is refused with a clear message. There is no way to send a raw OCPP message, because that is where coverage would quietly stop.
- **Faults, tags and settings are plugyard's own.** A fault is a physical cause from a fixed list. 1.6 reports it with an error code, and 2.0.1 with a `NotifyEvent`. A tag has a type, which 1.6 drops. A setting has one name, mapped to each version's key or variable. A value plugyard does not act on stays under its OCPP name.
- **Saved state holds facts too.** Saved state from before this change is converted once, when a site is opened: 1.6 connector *n* becomes EVSE *n* with one connector. A charger whose model moves to another version comes back as the same charger.
- **A 2.0.1 charger's Device Model is a view of the core**, like a status. The adapter builds its components and variables from the charger's EVSEs, connectors and settings, so a Chargerfile only lists what is particular to its model.
- **Adding a version means writing an adapter.** The core and the interface change only for behaviour that is new to the domain.
