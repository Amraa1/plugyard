# Share smart charging across OCPP versions

[Issue #50](https://github.com/Amraa1/plugyard/issues/50) adds OCPP 2.0.1 central smart charging using the shared charger core from [ADR 0010](0010-one-charger-core-with-an-adapter-per-ocpp-version.md). The adapter translates native profiles and keeps the information required to report them to the CSMS. The core evaluates limits and applies them to simulated charging. The protocol reference is [OCPP 2.0.1 Edition 4 and its published errata](https://openchargealliance.org/my-oca/ocpp/).

## Scope

Support one schedule per profile for conventional charging, in watts or amps. Support absolute, relative, daily recurring, and weekly recurring schedules where the profile purpose permits them. ISO 15118 schedule negotiation and AC phase switching are separate features. `NotifyChargingLimit` describes limits imposed by an external system and belongs with a future simulation of that input.

[ADR 0014](0014-simulate-iso-15118-behavior-for-csms-tests.md) sets the integration boundary for a future ISO 15118 follow-up.

## Profile precedence and reporting

In 2.0.1, a charger-wide maximum applies to the whole charger, a default can apply to one EVSE or every EVSE, and a transaction profile applies to its matching transaction on a single EVSE. The highest active stack level wins within a purpose, including when a charger-wide and an EVSE-specific default both apply. An active transaction profile takes precedence over the default. The charger-wide maximum still caps the result.

`GetChargingProfiles` selects installed profiles by their native scope and criteria. An omitted `evseId` searches every scope. An explicit `evseId: 0` selects profiles installed at charger scope. Send `Accepted` before `ReportChargingProfiles`, group the reports by installed EVSE and source (`CSO` for CSMS-installed profiles), and carry the request ID and continuation flag. Return `NoProfiles` if the filters match nothing. `ClearChargingProfile` applies the requested filters and returns `Unknown` when nothing matches.

## Power sharing and timing

A charger-wide cap is shared equally between charging EVSEs. A 30 kW cap gives two charging EVSEs 15 kW each, even if one EV only draws 5 kW. When one EVSE stops charging, the remaining EVSE can use the whole cap. Alternate connectors on the same EVSE share one allocation. This follows the existing 1.6 sharing policy and gives tests repeatable power readings across versions.

Schedule time follows the real clock independently of scenario speed. In 2.0.1 a relative schedule starts when the EV is both connected and authorized, regardless of `TxStartPoint`. This also applies when the CSMS supplies a profile with `RequestStartTransaction`. A first period of zero can hold energy delivery from the start.

Convert amps using the Chargerfile voltage and phase count. An explicit `numberPhases` can lower the phase count used in the calculation, bounded by the model's supply. Reject `phaseToUse` requests because Plugyard does not simulate selecting an individual phase.

## Composite schedules

Use the same limit and power-sharing rules to forecast a schedule. Treat each available idle EVSE as if a transaction started at the beginning of the forecast, using its default profile. With a 30 kW charger cap and two EVSEs that can use their full shares, the forecast gives each up to 15 kW while a lone EV charging in the simulation can draw up to 30 kW. A request for EVSE 0 returns the combined forecast, counting each EVSE once even when it has alternate connectors. Accept positive durations of up to seven days when the forecast fits the protocol limit of 1,024 periods. Accepted forecasts cover the full requested duration.

## Transaction events

A zero limit suspends energy delivery and reports `SuspendedEVSE`. With the default `PowerPathClosed` stop point, the same transaction continues when the offer rises. An `EnergyTransfer` start waits for power to flow. An `EnergyTransfer` stop ends the transaction if power drops to zero after flowing.

Use `ChargingStateChanged` for suspension and resumption. During ongoing charging, report a positive-to-positive change in offered rate as `TransactionEvent(Updated)` with `ChargingRateChanged` when it reaches `SmartChargingCtrlr.LimitChangeSignificance`. The threshold is writable and defaults to 10 percent. Periodic meter values report smaller changes. Expose the supported units, stack limit, periods per schedule, and installed profile count through the Device Model.

## Recovery

Charger-wide and default profiles survive restart and power loss on the same OCPP version. Transaction profiles end with their transaction. A switch between OCPP versions clears the installed profiles so the active adapter can report and clear every profile it enforces. The CSMS can install profiles for the new version after boot.

## Verification

Extend the independent 2.0.1 CSMS conformance test to install, report, and clear profiles, request a composite schedule, and verify that a profile changes the simulated power. Exercise a remote start with a profile, a zero limit and resumption, and profile recovery. Keep the existing 1.6 tests passing and document the 2.0.1 capabilities and limits.
