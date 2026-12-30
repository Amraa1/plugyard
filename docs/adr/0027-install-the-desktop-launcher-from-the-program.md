# Install the desktop launcher from the program itself

`plugyard desktop add` writes the Start menu shortcut, the macOS application and the Linux menu entry. The Windows installer carries `plugyard.exe` and runs it to do the whole installation. Every way of installing therefore uses the same tested Go code, and `plugyard update` and `plugyard uninstall` know what belongs to the program.

The macOS application is created on the user's own Mac and starts the installed program. A downloaded application would have to be signed and notarized, or macOS refuses to open it. Shipping one becomes sensible once the releases are signed.

The releases are built without C code, so that one machine can build all six. The tray library needs Cocoa on macOS, so there is no menu-bar icon there.
