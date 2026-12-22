# Let a scenario run outlive its initiating interface

A browser tab, UI server or CLI observer can disappear while timed actions are pending. Give each active run its own identity and independent execution lifetime so both interfaces can discover, inspect and cancel the same run without a permanent scheduler service.

Retain [one site per run](0017-scope-each-scenario-run-to-one-site.md) and [scenario time](0008-scenario-time-follows-the-speed-of-the-run.md). Preserve foreground CLI output, completion status and explicit interruption behavior. Disconnecting an observer alone does not cancel the run. Cancellation prevents remaining steps from being dispatched and reports actions already sent. It cannot undo those actions.

This requires active-run discovery and cleanup after exit or failure. It does not require durable history, resuming after reboot or a new scenario language.
