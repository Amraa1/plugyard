# Let a scenario run outlive its initiating interface

A browser tab, UI server or CLI observer can disappear while timed actions are pending. Give each active run its own identity and independent execution lifetime so both interfaces can discover, inspect and cancel the same run without a permanent scheduler service.

Retain [one site per run](0017-scope-each-scenario-run-to-one-site.md) and [scenario time](0008-scenario-time-follows-the-speed-of-the-run.md). Preserve foreground CLI output, completion status and explicit interruption behavior. Disconnecting an observer alone does not cancel the run. Cancellation prevents remaining steps from being dispatched and reports actions already sent. It cannot undo those actions.

This requires active-run discovery and cleanup after exit or failure. It does not require durable history, resuming after reboot or a new scenario language.

## Decided for v1.3.0

- **The site's process carries out its runs.** It already outlives every interface and owns the chargers, so no scheduler process is needed. A run ends with its site.
- **Ctrl+C cancels a run and a closed terminal does not.** Pressing Ctrl+C is a decision about the run, and losing a window is not.
- **A run keeps its site up.** A scenario can cut the power of the last charger and restore it in the same process.
- **The last 20 ended runs are kept in memory.** That is enough to read a result after the fact without a store to migrate and clean up.
- **The control protocol version is unchanged.** A site of an older version still answers everything else, and only a scenario run asks for a restart.
