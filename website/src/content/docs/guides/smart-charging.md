---
title: Test OCPP smart charging without a charger
description: Send a charging profile from your CSMS to a simulated charger, watch the power fall to the limit, and check the composite schedule.
---

This guide checks that a charging profile from your CSMS reaches the charger, limits the power, and goes away again.

## Before you start

- A charger that is online, with a connector of more than 11 kW. The [OCPP 1.6J](../../sites-and-chargers/ocpp-16/) and [OCPP 2.0.1](../../sites-and-chargers/ocpp-201/) setups create one with 50 kW.
- A tag that your CSMS accepts, and a way to send charging profiles from your CSMS.

## 1. Start a charge

```sh
plugyard exec FAST-16 plug
plugyard exec FAST-16 tap 04A1B2C3
plugyard wait FAST-16 charging
plugyard inspect FAST-16
```

Under `Connectors`, the charger shows `50.0 kW now`.

## 2. Send a limit of 11 kW

Send `SetChargingProfile` from your CSMS. This is the content for connector 1 in OCPP 1.6J. Set `startSchedule` to the current time in UTC.

```json
{
  "connectorId": 1,
  "csChargingProfiles": {
    "chargingProfileId": 1,
    "stackLevel": 0,
    "chargingProfilePurpose": "TxDefaultProfile",
    "chargingProfileKind": "Absolute",
    "chargingSchedule": {
      "startSchedule": "2027-01-15T09:00:00Z",
      "chargingRateUnit": "W",
      "chargingSchedulePeriod": [{ "startPeriod": 0, "limit": 11000 }]
    }
  }
}
```

In OCPP 2.0.1 the same limit for EVSE 1 is:

```json
{
  "evseId": 1,
  "chargingProfile": {
    "id": 1,
    "stackLevel": 0,
    "chargingProfilePurpose": "TxDefaultProfile",
    "chargingProfileKind": "Absolute",
    "chargingSchedule": [
      {
        "id": 1,
        "startSchedule": "2027-01-15T09:00:00Z",
        "chargingRateUnit": "W",
        "chargingSchedulePeriod": [{ "startPeriod": 0, "limit": 11000 }]
      }
    ]
  }
}
```

## 3. Check that the power fell

```sh
plugyard inspect FAST-16
plugyard logs FAST-16 --tail 20
```

`inspect` shows the new power and the profile:

```text
Connectors
  1  CCS2, 50kW  charging  11.0 kW now, meter 19 Wh

Charging profiles
  1  connector 1, TxDefaultProfile, stack level 0, Absolute: 11000 W from 0s
```

- The charger answered `SetChargingProfile` with `Accepted`.
- The next meter values report `11000` W for `Power.Active.Import`. Your CSMS must show the same.
- An OCPP 2.0.1 charger also sends a `TransactionEvent` with the trigger `ChargingRateChanged`.

## 4. Ask for the schedule

Send `GetCompositeSchedule` for the connector with a `duration` of `600`. The charger answers with one period of `11000` W. This is the limit that results from all installed profiles together.

## 5. Pause and continue

Send the profile again with a limit of `0`. The transaction stays open, and the charger reports that it paused the charge: `SuspendedEVSE` as the connector status in OCPP 1.6J, and as the `chargingState` in OCPP 2.0.1.

Then send `ClearChargingProfile`. The power returns to 50 kW, and `inspect` shows `none` under `Charging profiles`.

## When the result surprises you

- Schedules follow the real clock, even when the site runs at a higher speed.
- A limit in A becomes power through the voltage and the phases of the Chargerfile.
- A `TxProfile` is refused when no transaction runs, and it ends with its transaction.
- Among profiles for the same purpose, the highest stack level decides, even if its limit is higher.
- Site-wide limits across several chargers are not simulated. Your CSMS has to share the power itself.

## Clean up

```sh
plugyard exec FAST-16 unplug
plugyard stop FAST-16
```

Installed profiles are saved with the charger, so send `ClearChargingProfile` before you stop it if the next test must start without a limit. The [feature comparison](../../ocpp-features/) lists what each version supports.
