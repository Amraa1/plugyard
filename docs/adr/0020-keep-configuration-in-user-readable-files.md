# Keep editable configuration in ordinary Plugyard files

Both interfaces use Chargerfiles and site YAML as the editable definitions. A local model library references real files so users can inspect, share and reuse models without a second configuration database. Saved state still records what the simulator remembers at runtime.

The Web UI manages a configurable workspace by default. Editing an external project requires explicit authorization, a change preview and confirmation. Check for concurrent changes before writing. Preserve values outside the form, including environment references. Offer a copy when a change should apply to only one consumer of a shared model.

The workspace is a visible `Plugyard` folder in the home folder rather than Documents, which Windows and macOS often sync to a cloud service. Opening an external site file permits the Web UI to use it and its Chargerfiles only until the server stops. Imports copy the text unchanged, so that comments and environment references survive.

Saving a definition leaves running chargers unchanged. Applying a changed site definition requires a reviewed stop and `site up`. A normal `site start` restores saved state. Missing source files do not erase saved sites. Reconstruct only recoverable fields and ask for missing inputs before applying.
