# Read the simulator inventory without changing it

Opening Overview must leave even an older or unresponsive site untouched. Existing command discovery can remove a socket after a failed probe, migrate a database or abandon the entire listing on a version conflict. Provide a read-only inventory operation in the [shared operations layer](0018-share-cli-and-web-ui-operations.md) that returns independent results for each site and preserves existing command behavior.

A running process owns its live readings. Saved definitions establish identities when live inspection fails, but can describe a different moment or a future power-on. Keep their origin explicit and exclude stale observations from current totals. This lets a user diagnose one site while continuing to inspect the others without giving the browser authority to repair either.
