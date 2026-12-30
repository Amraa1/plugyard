# Create stopped sites without reconfiguring them

Preparing a site before a test must be safe to repeat, even after a charger has accumulated meter readings. Both interfaces save the complete definition without starting a process or changing declared startup behavior. A matching request preserves the saved state and can bring a down site back into view, while a running site or a changed definition causes the whole request to fail.

Compare resolved settings by site and charge point ID. An omitted charger name keeps the saved name. The absolute site file path matters because it supplies credentials at startup. Only the requirement for a password is saved.

Use normal `run` or `site up` to apply changes with the existing confirmation rules. See [ADR 0018](0018-share-cli-and-web-ui-operations.md) and [ADR 0020](0020-keep-configuration-in-user-readable-files.md).
