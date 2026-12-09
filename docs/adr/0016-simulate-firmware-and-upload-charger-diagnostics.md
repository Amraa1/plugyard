# Simulate firmware updates and upload charger diagnostics

[Issue #51](https://github.com/Amraa1/plugyard/issues/51) adds firmware updates and diagnostics to the 2.0.1 adapter. Simulated downloads, signature checks, and installation let developers exercise CSMS firmware workflows without hosting firmware images or provisioning signing keys. Diagnostics send the actual charger log so developers can verify that the CSMS receives it. Reuse the existing upload transports and destination policy. The reference is [OCPP 2.0.1 Edition 4, Part 2, sections F06, L01, L02, and N01](https://openchargealliance.org/my-oca/ocpp/).

## Firmware updates

Accept `UpdateFirmware` with both signing fields for the signed simulation or with neither for the unsigned simulation. Reject a request with only one signing field. After `Downloaded`, a signed update normally reports `SignatureVerified`. The `fail signature` action makes the next signed update that reaches this step report `InvalidSignature` and the `InvalidFirmwareSignature` security event. It keeps the previous firmware. The simulation uses the supplied fields to select the signed flow and performs no cryptographic verification.

Use the real clock for `retrieveDateTime`, `installDateTime`, and retry intervals. Use site speed for the simulated download and installation durations. Report `DownloadScheduled` for future retrieval and `InstallScheduled` when the download is ready and the installation time is still in the future. Keep the charger available until installation is due. At that point, let active transactions finish and make idle connectors unavailable for new transactions until installation finishes or fails. Keep this temporary restriction independent of any availability set by the CSMS. Omit the optional `ChargingStation.AllowNewSessionsPendingFirmwareUpdate` variable.

Reuse the 1.6 rules for deriving the firmware version from the filename in `location`. After a successful installation, save the version and report `InstallRebooting`. Reboot and send `BootNotification` with reason `FirmwareUpdate` and the installed version. After the CSMS accepts the boot, send `Installed` with the original request ID. A successful signed update also reports the `FirmwareUpdated` security event.

An accepted replacement cancels a pending firmware update and receives `AcceptedCanceled`. Reject a replacement once installation starts. A malformed or rejected request leaves the active update in place.

## Diagnostics uploads

Accept `GetLog` for `DiagnosticsLog` and return the filename. Use the same log as `plugyard logs`, including the existing placeholder for an empty log, and honor `oldestTimestamp` and `latestTimestamp`. Return `Rejected` for `SecurityLog` because Plugyard has no separate security log.

Reuse HTTP, HTTPS, FTP, FTPS, and SFTP, with the same destination allowlist, connection checks, and transport settings. Advertise these through the read-only `OCPPCommCtrlr.FileTransferProtocols` variable. For HTTP(S), use PUT and append the filename if the URL path ends in `/`. Otherwise use the supplied URL as-is, keeping its query string. FTP, FTPS, and SFTP use the supplied directory. OCPP 1.6 keeps its existing directory semantics.

Report `Uploading` and then `Uploaded` or a terminal failure such as `UploadFailure`. A valid replacement cancels the active upload, receives `AcceptedCanceled`, and reports `LogStatusNotification(AcceptedCanceled)` with the original upload's request ID. Ignore any late outcome from the canceled upload.

## Notifications and recovery

Send each request's response before its progress notifications. Correlate progress, cancellation, and completion with the operation's payload `requestId`, including zero. Support `fail download`, `fail install`, and `fail upload` in 2.0.1 with the existing behavior. Honor `retries` and `retryInterval` for downloads and uploads, with one attempt by default and a terminal failure after the last attempt.

Keep accepted operations and unsent status notifications in memory across a WebSocket disconnect or an ordinary simulated reboot. Preserve the firmware boot reason and pending completion across a connection loss during activation. If `InstallRebooting` cannot be acknowledged within the call timeout, activate the installed version and deliver any queued status when the connection returns. `stop` and `kill` discard unfinished operations and notifications. The installed firmware version survives in saved state.

For `TriggerMessage(FirmwareStatusNotification)`, return the latest status and its request ID, including after a terminal failure. Report `Idle` without a request ID before the first update and after a successful installation. For `TriggerMessage(LogStatusNotification)`, report `Uploading` with the active request ID while an upload is active and `Idle` without an ID otherwise.

## Verification

Extend the independent 2.0.1 CSMS conformance test to verify firmware progress, failure, the version reported at reboot, and the correlated `Installed` notification after boot. Verify the filename, requested time range, and uploaded bytes with an independent HTTP receiver. Cover failure and supersession, including the original request ID on cancellation. Keep the existing 1.6 behavior covered and document the 2.0.1 capabilities when they ship.
