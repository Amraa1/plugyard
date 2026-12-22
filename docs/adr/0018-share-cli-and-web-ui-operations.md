# Share simulator operations between the CLI and Web UI

The Web UI is a graphical interface to the operations behind the CLI. Extract those operations into Go code called by both interfaces so a transaction started through one remains visible and controllable through the other. Parsing terminal output or maintaining a second inventory would duplicate validation and lose target identity.

The site process still owns its chargers under [ADR 0001](0001-no-daemon.md). Resolve a charger within its site and include the EVSE and connector where required. Both interfaces use the existing control channel and saved state, including version checks. A displayed CLI equivalent describes an operation, it is never a shell command executed by the browser.

The UI server shares site subscriptions across tabs, reconciles snapshots with events and sends changes over Server-Sent Events (SSE). Its cache is disposable. The CLI and running sites work when the UI is absent.
