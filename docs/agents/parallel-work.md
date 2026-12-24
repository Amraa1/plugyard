# Parallel implementation

Use this workflow when multiple implementers will change the same repository.

## Before assigning work

1. Read the tickets, spec and relevant ADRs. Resolve open product or architecture choices with the user before implementation. List dependencies and identify which tickets can proceed together.
2. Fetch the target branch and record its commit with `git rev-parse origin/<target>`. Create one worktree and branch per ticket from that commit. Give the coordinator a separate integration worktree when the changes need to run together.
3. Assign an owner to each shared file. Agree on the functions, data, errors and lifetime rules at the boundaries. Name who will connect the implementations, rebuild generated files and test the combined behavior.

Give each implementer the ticket, base commit, worktree, owned files, interface agreement and acceptance checks. Report a conflicting assumption to the coordinator before changing a shared interface.

## Integrate and verify

Each implementer reports their local commit, checks run and remaining gaps. The coordinator checks the target for new commits, integrates in dependency order, resolves overlap and removes temporary adapters. Check the combined diff against the current target.

Run the repository checks on the combined branch. Exercise the actual built executable with an isolated data directory. For example, test that reopening the UI creates a fresh browser session while reusing the server, then stop the UI during charging and confirm the original API still reports charging.

Report the tested commit, target, outstanding checks and any differences between the local build and the installed command. Before cleanup, verify the merge into the intended target and check each worktree for local changes. Remove only authorized, clean worktrees with `git worktree remove`. Preserve worktrees containing unmerged work or a demo still in use.

## Local verification

From the worktree root in PowerShell 7, run one of the following commands.

| Command | Checks |
| --- | --- |
| `./scripts/verify.ps1 -Go` | Vet, full Go tests and a host executable built with the checked-in UI |
| `./scripts/verify.ps1 -UI` | Install locked UI dependencies, type-check, rebuild assets, build the host executable and run Playwright |
| `./scripts/verify.ps1 -All` | Both sets of checks plus documentation links |

The script uses native Go when available. Add `-Docker` to force the Linux container, also used when Go is missing. Docker reuses module and build cache volumes and cross-compiles for the host. Go tests run on Linux in this mode. Browser tests run on the host with temporary data directories.

UI checks require Node.js and npm. By default the script installs Playwright Chromium. Set `$env:PLAYWRIGHT_CHANNEL = 'chrome'` to use installed Chrome. Review changes to `internal/webui/static` after a rebuild. For a Windows demo, run `.\plugyard.exe ui` from the verified worktree.
