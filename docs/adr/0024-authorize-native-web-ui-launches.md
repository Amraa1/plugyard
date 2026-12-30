# Authorize each native Web UI launch separately

The [local Web UI](0019-serve-the-web-ui-locally.md) can manage a user's environment, so knowing its loopback address must never grant access. A native launch opens an HTML file readable only by that user. This keeps the credential out of CLI output and browser command arguments while allowing passwordless access.

The file hands the tab a one-use credential in a URL fragment. The tab immediately removes the fragment from its history entry and exchanges the credential for a browser session. The file expires after two minutes or on redemption. A session lasts up to twelve hours, survives refresh in that tab and becomes invalid when the UI server stops. Opening the address alone shows the welcome screen without access to private data.

The foreground server belongs to one OS user and Plugyard data directory. Later launches obtain fresh files from that server through private local control. Closing a tab leaves the server running. Stopping the server leaves sites, transactions, the API and scenario runs alone.

This handoff assumes a shared local filesystem between the launcher and browser. Containers are out of scope, as decided in [ADR 0019](0019-serve-the-web-ui-locally.md). Browser management has no filesystem access until workspace operations can enforce the scope in ADR 0019.
