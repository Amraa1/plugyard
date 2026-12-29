# Keep Web UI preferences in a file per environment

Browser storage is the usual home for display choices, but it belongs to one address including the port. The Web UI moves to another port when its own is busy, which would make every saved choice appear to reset. The preferred port must also be known before a browser connects.

Save preferences in one readable JSON file inside the private UI directory of each Plugyard environment. One UI server already serves one environment, so it can own the file and update every open tab. A file shared by all of a user's data directories would make their servers compete for one port. The browser may cache the theme to avoid a flash while loading, but the file wins.

Only `plugyard ui` and the Web UI read this file. It never supplies defaults to other commands, unlike the [definitions both interfaces share](0020-keep-configuration-in-user-readable-files.md). It never holds passwords. A damaged file must not prevent startup, and fields written by a newer version survive a save by an older one.
