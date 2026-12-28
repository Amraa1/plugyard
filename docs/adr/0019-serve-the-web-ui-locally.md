# Serve the embedded Web UI on demand

Site creation, configuration edits and lifecycle control exceed the authority of the [HTTP API](0006-http-api-beside-the-command-line.md) and [MCP tools](0007-mcp-tools-inside-the-http-api.md). Serve embedded assets and private management requests together on a separate local listener. This preserves the existing public contracts and avoids installing a mandatory service.

A launcher establishes a local browser session without a password prompt. Check host, session and request origin, protect mutations against cross-site requests and restrict file access to the workspace and explicitly authorized files. A local port alone grants no authority. Keep credentials out of persistent URLs, logs and examples.

Desktop launchers reuse one UI server per user and environment. Optional launch at sign-in starts only the UI. Quitting it releases the listener without stopping sites or scenario runs. The Web UI is not meant for containers, so the Docker image offers the CLI and API only. Remote administration remains outside this decision.
