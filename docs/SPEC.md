# plugyard V1 specification

Status: agreed and reviewed design, partly implemented. Progress is tracked in the milestone issues.
Terms in **bold** on first use are defined in [CONTEXT.md](../CONTEXT.md).

## 1. Purpose

Plugyard simulates OCPP chargers so anyone can develop and test a **CSMS** without physical hardware. Its CLI uses Chargerfiles, site YAML and commands such as `ps`, `logs` and `exec`. The [v1.3.0 design](v1.3.0-plan.md) adds a **Web UI** over the same operations. Section 15 describes the agreed changes, pending implementation.

- Repository and Go module: `github.com/Amraa1/plugyard`
- License: Apache-2.0
- Languages: Go and, for the v1.3.0 browser interface, TypeScript
- Platforms: Windows, Linux, macOS (x86-64 and ARM64)

### Users

1. People running one charger or many against a local or staging CSMS through the CLI, Web UI or both.
2. Scripts, CI jobs and AI agents automating tests (sections 12 and 14).

### Scale

One site must run 2,000 simulated chargers on a developer laptop with low CPU and memory use. See [section 9](#9-running-and-saved-state) for the measured OCPP 1.6 workload.

## 2. Scope

### In V1

- OCPP 1.6J and 2.0.1 over WebSocket
- Feature profiles: Core (complete), Firmware Management, Remote Trigger, Smart Charging
- `ws://`, and `wss://` with HTTP Basic Auth (security profile 2), with an option to skip certificate verification
- A minimal EV model that produces realistic meter values
- Chargers defined in files, driven by commands and by scenarios
- Charger state saved to disk, surviving stops, terminal exits and machine shutdowns
- An HTTP API for callers with no shell on the machine, added after V1 (section 14, ADR 0006)
- Tools for AI agents over the Model Context Protocol (MCP), served by the API, added after V1 (section 14, ADR 0007)
- Declared state in a site file, for a site that is left running for others to look at, added after V1 (section 6, ADR 0009)

### Not in V1

- Local Auth List and Reservation profiles; the charger answers `NotSupported`
- Fetching firmware: a firmware update reports its statuses, and no file is downloaded
- Logging in to an SFTP server with a key, and checking an SFTP server's key against one known beforehand
- Client certificates (security profile 3)
- ISO 15118 and Plug & Charge
- EVs as persistent entities
- Load-testing features: ramp-up profiles, throughput reports, multi-machine runs
- Deliberate protocol violations (malformed messages, missing or late responses, wrong ordering)
- A user-side build step or hosted model registry. The v1.3.0 model library uses ordinary Chargerfiles.
- A required daemon, system service or automatic site startup after reboot. UI launch at sign-in is optional.
- Through the HTTP API: anything but actions on chargers and reading them (section 14)
- An MCP server that the agent's client starts on its own machine; the command line and the guide serve an agent there (section 12)
- Assertions, conditions or loops in scenarios
- Commands `events`, `pause`, `attach`
- Waiting for an OCPP message or a log line; `wait` waits for a state

## 3. Concepts

| Concept | Meaning |
|---|---|
| **Chargerfile** | A YAML file declaring one model |
| **Model** | A kind of charger: vendor, model name, firmware, connectors, power, default configuration, behavior settings |
| **Charger** | One simulated instance, known to the CSMS only by its **charge point ID** |
| **Name** | A second handle for a charger, used only on the command line and unique on the machine. It is given by the user or made up, as Docker names containers |
| **Connector** | A numbered outlet on a charger (1, 2, ...), as in OCPP 1.6 |
| **Site** | A named group of chargers declared in a site file and started together |
| **EV** | The simulated vehicle on a connector; four parameters that exist only while plugged in |
| **EV preset** | A named set of EV parameters in a site file |
| **Charge curve** | The share of its maximum power an EV accepts at each state of charge |
| **Scenario** | A file of timed actions run against a running site |
| **Declared state** | The state a site file says a charger is in each time it powers on |

Every charger belongs to a site. A charger started with `plugyard run` belongs to an implicit site named after its charge point ID.

## 4. Command reference

Rules that apply to every command:

- Required values are positional arguments; optional values are flags.
- A charger argument is a charge point ID or a name. It also accepts a glob pattern (`'FAST-*'`, `'*'`), which is matched against both and acts on every match.
- Charger commands see chargers from all sites. `-s, --site <name>` narrows to one site.
- The same charge point ID may exist in two sites. A command whose charger argument is ambiguous fails and asks for `-s` or the charger's name. A name is never ambiguous.
- Output is labelled with the charge point ID, since that is what the CSMS shows. The name is shown by `ps`.
- `--format json` is available on `ps`, `site ls`, `inspect`, `stats`, `logs`, `site logs`, `info`, `scenario run`, `scenario attach`, `scenario ps`, `exec`, `start`, `stop`, `restart`, `kill` and `rm`. It prints one JSON object per line, as Docker does. `inspect` and `info` print a single object. Fields are only ever added to these objects, never renamed or removed.
- Output is colored when it goes to a terminal: green for `ok`, `online`, `running` and `Charging`; yellow for `connecting`, `Preparing`, `Finishing` and the suspended statuses; red for `failed`, `offline` and `Faulted`. Color is never the only signal, and it is switched off when output is piped or redirected or when the `NO_COLOR` environment variable is set.
- Exit codes: `0` success, `1` runtime failure, `2` usage or validation error.
- Starting a site whose name is already running fails with exit code `1`. This includes a second `plugyard run` with the same charge point ID.

### Site commands

Site commands act on the `site.yaml` in the current directory unless `-f, --file <path>` or `-s, --site <name>` says otherwise.

| Command | Effect |
|---|---|
| `plugyard site up [--no-start] [-d] [-y] [--speed N] [--connect-rate N] [--api <address>]` | Read the site file, create the site's chargers, reusing saved state, and start all of them but those declared `stopped` (section 6). Runs in the foreground showing the log of every charger, as `docker compose up` does; `-d` runs it in the background. `--api` also serves the API while the site runs (section 13). |
| `plugyard site stop` | Power off all chargers. They stay listed in `ps -a`. State is kept. |
| `plugyard site start` | Power on every charger of a stopped site, in the background, as saved, or in its declared state where it has one. Those declared `stopped` stay off. Passwords are read from the original site file when needed. |
| `plugyard site down [--reset]` | Stop and remove the chargers from the listing. Saved state is kept unless `--reset` is given, which wipes it. |
| `plugyard site ls [-a]` | List running sites. `-a` includes sites that are `stopped` or `down`. `plugyard site list` and `plugyard sites` are equivalent. |
| `plugyard site logs [-f] [--events] [--since <when>] [--tail N]` | Show the log of every charger of the site. Here `-f` follows, as in `docker compose logs`; another site file is named with `--file`. |
| `plugyard site validate` | Check the site file and the Chargerfiles it references without starting anything, and list the chargers it would create with their charge point IDs. |

- `site up -d` starts a background copy of plugyard, waits until it reports the site running, and returns (see ADR 0005). Its chargers log to the site's log files like those of any other site; `site logs -f` follows them. It keeps running after the terminal closes, and ends when the user signs out.
- `site stop` and `site down` shut a site down in an orderly way: transactions end with `StopTransaction`, then connections close. They work on a site in the foreground of another terminal as well as one in the background. Pressing Ctrl+C in a foreground `site up` does the same as `site stop`.
- `site up` and `site start` differ as in Docker compose. `site up` reads the site file again and applies what changed. `site start` restores the saved definition and works from any directory with `-s <name>`. A site that was taken down is refused by `site start`, with a message to use `site up`.
- A site is `running` while its process lives, `stopped` when it has saved state and no process, and `down` after `site down`. A site whose process was killed or crashed shows as `stopped`.
- `site down --reset` does not ask for confirmation.
- Every charger connects at once by default. `--connect-rate N`, or `connectRate:` in the site file, limits new connections to N per second; `0` means no limit.
- On Linux and macOS each connection uses one of the process's open files. `site up` raises that limit itself where the system allows, and otherwise stops with a message giving the `ulimit -n` value needed.
- In the foreground log, each charge point ID has its own color on a terminal.

### Charger commands

| Command | Effect |
|---|---|
| `plugyard ps [-a]` | List running chargers with name, site, charger state (`connecting`, `online` or `offline`) and each EVSE state, after its connector number (`1:charging`) or, for OCPP 2.0.1, its EVSE and connector (`2/1:charging`); `-a` includes stopped ones, shown as `stopped` with the status each connector will report on start, by its saved and its declared state. |
| `plugyard wait <charger>... <state> [--evse N] [--connector N] [--timeout <time>]` | Wait until every named charger is in a state (see below). |
| `plugyard logs <charger> [-f] [--events] [--since <when>] [--tail N]` | Show events and OCPP messages (section 11). |
| `plugyard stats [--no-stream]` | Live table of power, energy on the meters, transactions and message counts per running charger, with a total after the charger rows. |
| `plugyard inspect <charger>` | Full state of one charger: model, connectors, EVs, transactions, charging profiles, configuration keys and the messages still owed to the CSMS. Works on a stopped charger. Never shows a password. |
| `plugyard start <charger>...` | Power on. |
| `plugyard stop <charger>...` | Orderly shutdown. State is kept. |
| `plugyard restart <charger>...` | `stop` then `start`. |
| `plugyard kill <charger>...` | Power cut. State is kept as it was last saved. |
| `plugyard rm [-f] <charger>...` | Wipe the charger's saved state. Refuses a running charger unless `-f`, which stops it first. The charger is recreated fresh on the next `site up` if the site file still declares it. |
| `plugyard run <Chargerfile> --csms <url> --id <charge point ID> [-d] [--no-start]` | Start one charger without a site file, in an implicit site named after the ID. |

**The `charger` suite.** Every charger command also exists under `plugyard charger`, as Docker has `docker container ls` beside `docker ps`. A suite command is the short command under a second name, with the same flags, output and exit codes:

| Suite command | Short command |
|---|---|
| `plugyard charger ls` | `plugyard ps` |
| `plugyard charger exec`, `inspect`, `logs`, `stats`, `wait`, `run` | `plugyard exec`, `inspect`, `logs`, `stats`, `wait`, `run` |
| `plugyard charger start`, `stop`, `restart`, `kill`, `rm` | `plugyard start`, `stop`, `restart`, `kill`, `rm` |

The command line thus has three suites: `site`, `charger` and `api` (section 14). The short commands are the ones this document uses.

`start`, `stop`, `restart`, `kill` and `rm` accept one or more charger arguments and print one result per charger.

- Each argument must match before the command changes any charger. Overlapping arguments act on a charger once. After selection, failures are reported per charger and cause a nonzero exit status.

- `stop` asks, `kill` cuts, and only `rm` deletes. A killed charger still exists and comes back with `start`.
- Stopping, killing or removing the last running charger of a site ends the site's process; the site is then `stopped`.
- `start` on a charger whose site has no process starts the site in the background with only the named chargers powered on. The others stay stopped until they are started or `site start` is run.
- `stop` on a charger that is already stopped succeeds. `kill` on one fails.
- `rm` does not ask for confirmation. Removing the last charger of a site removes the site.

With `--no-start`, `run` and `site up` save the definition and return without launching a site process or opening a CSMS connection. The chargers appear in `ps -a`. A later `site start` honors declared startup states. Speed and connection rate overrides persist. Combining `--no-start` with `--detach`, `--yes`, `--rm` or `--api` is a usage error.

An identical retry preserves saved state and names. It restores visibility for a down site. A running site or any change to the resolved definition, including membership or the absolute site file path, rejects the entire request. Use ordinary `run` or `site up` for configuration changes. See [ADR 0023](adr/0023-create-stopped-sites-without-reconfiguration.md).

`run` stays in the foreground printing the charger's log until interrupted, then shuts the charger down in an orderly way. With `-d, --detach` it starts the charger in the background as `site up -d` does, prints how to follow its log and how to stop it, and returns; `plugyard stop <ID>` shuts it down. `--detach` and `--rm` cannot be used together, since a charger in the background runs from its saved state. Its state is saved like that of any other charger: running the same charge point ID again brings the same charger back, and `plugyard rm <ID>` wipes it. `--name <name>` gives the charger its name. `--rm` saves nothing, for a throwaway charger. `-y` answers the question `site up` asks when the Chargerfile no longer fits the saved state. It also accepts `--speed N`, with the same meaning as on `site up`, `--password <password>` for HTTP Basic Auth, which falls back to the `PLUGYARD_CSMS_PASSWORD` environment variable so the password can stay off the command line, `--insecure-skip-verify`, and `--allow-upload <host>`, which may be repeated, and `--upload-insecure-skip-verify`, which mean what `uploads.allow` and `uploads.insecureSkipVerify` mean in a site file.

### Actions

```
plugyard exec <charger> <action> [arguments] [--evse N] [--connector N]
```

| Action | Arguments | Effect |
|---|---|---|
| `plug` | `--ev <preset>`, `--battery`, `--soc`, `--max-power`, `--target-soc`, `--curve <name>` | Plug an EV into the connector |
| `unplug` | | Remove the EV |
| `tap` | `<tag>`, `--type <type>` | Present a tag, which can authorize, start or stop a transaction |
| `stop` | | Stop the transaction and leave the EV plugged in |
| `unlock` | | Release the cable and end any running transaction |
| `fault` | `<kind>`, `--info <text>`, `--vendor-code <code>`, `--stops-charging` or `--keeps-charging` | Report a fault |
| `clear` | | Recover from the fault |
| `offline` | `--for <duration>` | Drop the network connection; the charger keeps running |
| `online` | | Restore the network connection |
| `reboot` | | Reboot the charger |
| `fail` | `<step>`: `download`, `install`, `upload` or `signature` (2.0.1) | Make the next matching firmware or diagnostics step fail |

- With no address, `fault`, `clear`, `offline`, `online`, `reboot` and `fail` act on the whole charger. Driver actions use the sole EVSE or ask for an address.
- `--evse N` uses the core EVSE number. With both fields, `--connector N` is the connector within the EVSE. With only `--connector N`, OCPP 1.6 uses its native connector number. Its connector 0 addresses the whole charger for `fault` and `clear`.
- The same address rules apply to the JSON and scenario fields `evse` and `connector`.
- Tag types are Central, DirectPayment, eMAID, EVCCID, ISO14443, ISO15693, KeyCode, Local, MacAddress, NoAuthorization and VIN. The default is ISO14443. OCPP 1.6 transmits the identifier alone and limits it to 20 characters.
- `exec` waits for the immediate outcome of the action and prints it, for example that a tag was accepted and a transaction started, or that the CSMS rejected the tag.
- The exit code is `0` when the action was delivered, whatever the CSMS answered. A rejected tag is the CSMS's answer and not a failure. Exit code `1` means the action could not be carried out, for example because no charger matched or the connector already has an EV.
- `exec` prints one line per matched charger, sorted by charge point ID: the ID, the connector, `ok` or `failed`, and the outcome or the reason. When the charger argument matched several chargers the action runs on every one of them, a summary line follows (`18 of 20 succeeded, 2 failed`), and the exit code is `1` if any failed. Chargers on which the action worked are not rolled back.
- `exec` also accepts `--format json`.

### Waiting for a state

```
plugyard wait <charger>... <state> [--evse N] [--connector N] [--timeout <time>] [-s, --site <name>]
```

`wait` returns when every named charger is in the state. A script uses it in place of a guessed sleep between an action and a check.

- The state is one of:

  | Kind | States | About |
  |---|---|---|
  | EVSE state | `idle`, `authorized`, `plugged`, `started`, `charging`, `suspended-ev`, `suspended-evse`, `finished`, `faulted`, `unavailable` | The addressed EVSE or the sole EVSE. OCPP 1.6 starts charging as soon as it opens the transaction, so it skips `started` |
  | Native OCPP 1.6 status | `Available`, `Preparing`, `Charging`, `SuspendedEV`, `SuspendedEVSE`, `Finishing`, `Faulted`, `Unavailable`, `Reserved` | Matched against the connector's OCPP status |
  | Charger state | `online`, `offline`, `connecting`, `stopped` | The whole charger. A boot that is Pending or Rejected leaves it connecting |

  JSON readings use core `evse` and `connector` numbers and give native addresses and statuses under `ocpp`. A charger-wide fault or unavailability is a separate field. `inspect` includes the boot status, when a charger that was not accepted asks again (`bootRetryAt`), and the physical facts behind EVSE states.
- Several chargers may be given, each by its charge point ID, its name or a pattern. `wait` returns when all of them are in the state at the same moment.
- `--timeout` is how long to wait, `30s` unless given; `0` waits without limit. It is real time, whatever the `--speed` of the site.
- Exit code `0`: the state was reached, or the chargers were in it already. One line per charger is printed, such as `CP-1: connector 1 is Charging`.
- Exit code `1`: the time ran out. One line for each charger that is not in the state is printed to standard error, such as `CP-1: connector 1 is Preparing, not Charging, after 30s`.
- Exit code `2`: the state is not one of the list, an argument matches no charger, or a charger has no connector of that number.
- A stopped charger is `stopped` and has no connector status, so waiting for one on it runs out of time.

### Other commands

| Command | Effect |
|---|---|
| `plugyard scenario run <file> [-s <site>] [--fail-fast] [--step N] [--from N] [--to N] [--speed N]` | Run a scenario against a running site (section 10). |
| `plugyard scenario run -d <file>` | Start a run and return without waiting for it. |
| `plugyard scenario ps [-a] [-s <site>]` | List the active scenario runs; with `-a`, also those that ended. |
| `plugyard scenario attach <run>` | Follow a scenario run from any terminal. |
| `plugyard scenario cancel <run>` | End a scenario run before its next step. |
| `plugyard scenario validate <file> [-s <site>]` | Check a scenario and show its plan without running it. |
| `plugyard init [directory] [--csms <url>] [--force] [--agents]` | Write a starter `site.yaml`, `Chargerfile` and `scenario.yaml`; with `--agents`, also install the skill for AI agents (section 12). |
| `plugyard agents guide` | Print the guide for AI agents (section 12). Bare `plugyard agents` prints the same guide. |
| `plugyard agents skills [directory]` | Install the Plugyard skill into a project. The directory defaults to the current one. |
| `plugyard agents mcp` | Show local API status and MCP connection instructions. |
| `plugyard schema <chargerfile\|site\|scenario>` | Print the JSON schema of a file type. |
| `plugyard version` | Print the version and nothing else, such as `v0.1.1`, so that a script can use it as it is. |
| `plugyard info` | Show build details, OCPP versions, the data directory, sites, and local API status and warnings. Include this output in a problem report. |
| `plugyard update [--check] [-y, --yes]` | Replace the program with the latest release, restarting what is running (section 13). |
| `plugyard uninstall [-y, --yes] [--keep-data]` | Remove the program, and the saved chargers and logs (section 13). |
| `plugyard desktop add [--path]` | Add a launcher for the Web UI to the user's applications, or point it at this program (section 13). |
| `plugyard desktop remove` | Take that launcher away and keep the program. |

In JSON, `info` includes an `api` status object and a `warnings` array. A running API reports `auth` as `not-required` for local calls with no tokens, `required` when a token is needed, or `unavailable` when a network listener has zero tokens. If the token configuration cannot be read, `auth` is `unknown`. The text output warns about network-facing HTTP and network listeners with zero tokens.

`stats` shows power, energy, transactions and message counts for running chargers.

- In a terminal it refreshes every second until Ctrl+C, busiest chargers first, showing as many as fit on the screen.
- With `--no-stream`, with `--format json`, or when the output is not a terminal, it prints once, with every charger, sorted by charge point ID.
- The last table row totals all matching chargers, including rows hidden in the live view. JSON has one record per charger.
- Power is what the charger delivers now over all its connectors, and energy is the sum of its meter registers.
- Message counts are since the charger was powered on. They are not saved.

## 5. Chargerfile

YAML, in a file named `Chargerfile` or `*.chargerfile.yaml`. A JSON schema is published for editor support (section 12).

```yaml
vendor: Acme
model: FastOne 50
firmware: 1.4.2
ocpp: 1.6                    # the OCPP version the charger speaks
connectors:
  - { id: 1, type: CCS2, maxPower: 50kW }
  - { id: 2, type: CHAdeMO, maxPower: 50kW }
settings:
  heartbeatInterval: 5m
  meterValueSampleInterval: 1m
dataTransfer: [com.acme]     # vendor IDs whose DataTransfer requests are accepted
voltage: 230                 # volts; with phases, turns a limit in amps into power
phases: 3                    # 1, 2 or 3
onEvFull: stop               # stop | suspend
startOn: tap                 # tap | plug
startTag: FREEVEND           # tag used when startOn is plug
```

| Field | Meaning |
|---|---|
| `vendor`, `model`, `firmware` | Sent in `BootNotification` |
| `ocpp` | The OCPP version the charger speaks. Use `1.6` (the default, also written `1.6J`) or `2.0.1`. A site can mix charger models that speak different versions. |
| `evses` | Numbered EVSEs, each with a maximum power and one or more connectors with a type. OCPP 1.6 flattens them into connectors numbered across the charger. One connector per EVSE can charge at a time |
| `connectors` | Shorthand for one connector per EVSE |
| `settings` | Plugyard settings with durations such as `30s` and `5m` |
| `ocppConfig` | Writable native keys. A mapped key sets the corresponding plugyard setting. Other keys are kept as text and can be read and changed by the CSMS |
| `dataTransfer` | Vendor IDs for which a `DataTransfer` request from the CSMS is answered `Accepted`. Any other vendor ID is answered `UnknownVendorId` |
| `voltage`, `phases` | The electrical supply, used only to turn amps into power and back: power = amps x `voltage` x `phases`. Defaults: 230 and 3. A single-phase wallbox sets `phases: 1`; a DC charger can set its DC voltage and `phases: 1` |
| `onEvFull` | `stop` (default): end the transaction and go to `Finishing`. `suspend`: report `SuspendedEV` and keep the transaction open. |
| `startOn` | `tap` (default): a transaction starts when a tag is presented. `plug`: it starts on plug-in using `startTag`. |

A file may set each setting once. Use the plugyard name under `settings` or the version's key under `ocppConfig`. The OCPP 1.6 adapter generates read-only keys such as `NumberOfConnectors`, `SupportedFeatureProfiles`, `GetConfigurationMaxKeys` and the smart charging limits.

For OCPP 2.0.1, use [the Device Model settings and variables](#ocpp-201) below.

| Setting | OCPP 1.6 key |
|---|---|
| `heartbeatInterval` | `HeartbeatInterval` |
| `connectionTimeout` | `ConnectionTimeOut` |
| `meterValueSampleInterval` | `MeterValueSampleInterval` |
| `meterValues` | `MeterValuesSampledData` |
| `stopMeterValues` | `StopTxnSampledData` |
| `stopOnInvalidTag` | `StopTransactionOnInvalidId` |
| `transactionMessageAttempts` | `TransactionMessageAttempts` |
| `transactionMessageRetryInterval` | `TransactionMessageRetryInterval` |
| `allowOfflineUnknownTag` | `AllowOfflineTxForUnknownId` |
| `authorizationCache` | `AuthorizationCacheEnabled` |
| `authorizeOffline` | `LocalAuthorizeOffline` |
| `authorizeRemoteStart` | `AuthorizeRemoteTxRequests` |
| `meterSaveInterval` | `MeterSaveInterval` |

`inspect` shows the effective values under `settings` and the native view under `ocpp.configuration`. A CSMS configuration change is saved with the plugyard setting name where one exists.

## 6. Site file

Default filename `site.yaml`.

```yaml
name: depot-north
csms:
  url: wss://csms.example.com/ocpp     # the charge point ID is appended
  password: ${CSMS_PASSWORD}
  insecureSkipVerify: false
speed: 1
connectRate: 0                         # new connections per second; 0 = no limit
log: { maxSize: 10MB, files: 3 }       # the cap of the site's log; these are the defaults
uploads: { allow: [files.example.com] } # where else diagnostics may be uploaded to (section 8)
evs:
  compact:   { battery: 40kWh, maxPower: 50kW }
  longrange: { battery: 82kWh, maxPower: 230kW, soc: 10%, targetSoc: 80%, curve: dc-fast }
chargers:
  fast:
    model: ./fast.Chargerfile
    count: 20
    id: "FAST-{n:03}"                  # FAST-001 ... FAST-020
    ev: longrange                      # default EV for these chargers
  lobby:
    model: ./ac.Chargerfile
    id: "LOBBY-1"
    name: front-desk                   # optional; a name is made up otherwise
    settings: { meterValueSampleInterval: 10s }
```

- `name` identifies the site and must be unique per user.
- `csms` applies to the whole site; a charger entry may override any part of it.
- Each entry under `chargers` instantiates a model `count` times (default 1), with optional `settings` and `ocppConfig` overrides and a default `ev`.
- Entry names (`fast`, `lobby`) are used only inside the file. Everywhere else a charger is known by its charge point ID or its name.
- `name` gives a charger its name, and is allowed only on an entry that creates one charger. Every other charger gets a made-up name of the form `adjective_noun`, such as `brisk_volt`, when it is first created. A name is letters, digits, `_`, `.` and `-`. It stays with the charger until `rm` or `--reset`, and a name already in use on the machine is refused.
- A Chargerfile path is relative to the site file.
- `uploads.allow` lists hosts, by name or address, that diagnostics may be uploaded to besides the machine the CSMS is on (section 8). An entry is a host alone: no scheme, port or path. `uploads.insecureSkipVerify: true` turns off the check of the certificate of an `https` or `ftps` server.
- `log` caps the site's log (section 11): at most `files` files of `maxSize` each. `maxSize` takes `kB`, `MB` or `GB` and is at least `1kB`; `files` is from 1 to 100.
- Unknown settings are errors, and `site validate` reports every problem at once.

### Charge point IDs

An entry gets its charge point IDs from an **ID template** or from a list.

| Setting | Meaning |
|---|---|
| `id: "FAST-{n}"` | `{n}` is the charger's number, counting from 1: `FAST-1`, `FAST-2`, ... |
| `id: "FAST-{n:03}"` | `{n:03}` pads the number with zeros to three digits: `FAST-001` |
| `start: 202310090165` | Count from this number instead of 1, for IDs that look like serial numbers |
| `ids: [12994897, p025b2036387]` | An explicit list, for IDs that follow no pattern. Replaces `id`, `count` and `start` |

- An entry with `count` above 1 must have `{n}` in its template.
- The same charge point ID twice in one site file is an error.

### Declared state

An entry may declare the state its chargers are in each time they power on. It is for a site that is left running for others to look at, such as one on a shared staging server that must show an example of every charger state at all times.

```yaml
chargers:
  lobby:
    model: ./wallbox.Chargerfile
    id: "LOBBY-1"
    state:
      evses:
        1: { ev: longrange }           # an EV is plugged in
  wall:
    model: ./wallbox.Chargerfile
    id: "WALL-1"
    state:
      evses:
        1: { ev: longrange, renew: 5m }   # and a fresh one comes when it is full
  bay:
    model: ./Chargerfile
    id: "BAY-1"
    state:
      fault: internal-error           # the charger as a whole
      evses:
        2: { fault: { kind: ground-failure, info: RCD tripped, vendorCode: E42 } }
  free:
    model: ./Chargerfile
    id: "FREE-1"
    state:
      evses:
        1: {}                          # nothing plugged in and no fault
  gone:
    model: ./Chargerfile
    id: "GONE-1"
    state: { connection: offline }     # stays away across restarts
  spare:
    model: ./Chargerfile
    id: "SPARE-1"
    state: { connection: stopped }     # declared and never started
```

| Setting | Meaning |
|---|---|
| `connection: offline` | The charger powers on with its network connection taken down, as after `exec <charger> offline`, and stays away until `exec <charger> online` |
| `connection: stopped` | `site up` and `site start` create the charger and leave it powered off. `plugyard start <charger>` powers it on until it is stopped |
| `evses` | EVSEs by number. Each can specify an `ev`, `renew`, `fault`, and an optional `connector` within the EVSE |
| `connectors` | Native OCPP 1.6 form. `0` is the charger as a whole |
| `fault` | The fault on the whole charger |
| `ev: <preset>` | An EV of that EV preset is plugged in. Not for connector `0` |
| `renew: <time>` | The declared EV is renewed when it is done (below). A time such as `30s`, `5m` or `1h30m`. Only beside `ev` |
| `fault: <kind>` | The fault kind or native OCPP 1.6 code. A mapping may also supply `stopsCharging`, `info` and `vendorCode` |

- **Declared state is applied every time the charger powers on**, by any command: `site up`, `site start`, `start`, `restart`, and a start after `kill`. Where it speaks, it takes the place of the saved state (ADR 0009). A reboot and a `Reset` from the CSMS are not a power-on and apply nothing.
- **A change made by hand lasts until the charger next powers on.** `plugyard restart <charger>` puts one charger back in its declared state.
- **A connector that is listed is declared whole**: with no `ev` nothing is plugged in, and with no `fault` it has none. A connector that is not listed follows the saved state.
- **What the CSMS set is not declared and still persists.** A connector it made `Unavailable` stays so, and meter readings are untouched.
- **A declared EV is a new arrival each time**: a fresh EV at the preset's starting state of charge, in place of any EV in the saved state. Its parameters are worked out as for a plug that names the preset. On a model with `startOn: plug` a transaction starts with `startTag` at power-on, and the CSMS hears of it once the charger has booted.
- **A declared EV with `renew` is renewed when it is done**, so that its connector stays of use with nobody running `unplug` and `plug`: `1: { ev: longrange, renew: 5m }`.
  - An EV is done when it is at its target and its connector has no transaction. One whose transaction ended before it was full is not done: it can be charged again without unplugging (section 8).
  - The EV leaves after the `renew` time, as `unplug` does, and a fresh one arrives after the same time again, as `plug` does. The connector reports `Finishing`, `Available`, `Preparing`.
  - The time is real time, whatever the speed of the site, so that each status lasts long enough to be seen.
  - With `startOn: plug` the fresh EV starts a transaction, and the connector keeps cycling through `Charging`.
  - With `onEvFull: suspend` the transaction stays open, so the EV is not done and the connector stays `SuspendedEV`.
  - Only the declared EV is renewed. An EV plugged in by hand never is, and it takes the place of a fresh one that was on its way. When the declared EV is unplugged by hand, nothing arrives until the charger next powers on.
  - This is the one part of declared state that acts between power-ons.
- **A site whose chargers are all declared `stopped`** comes up with none powered on. `site up` and `site start` say so, with exit code `0`.
- On an entry with `count` above 1 the block applies to every charger of the entry.
- `inspect` shows a charger's declared state, and `site validate` shows it beside each entry. `ps -a` shows a stopped charger with the statuses its declared state gives it.

### Environment variables

| Form | Meaning |
|---|---|
| `${VAR}` | The value of the environment variable. It is an error if the variable is not set, so that a missing password or URL is caught at once and named |
| `${VAR:-fallback}` | The value of the variable, or `fallback` when it is not set or empty |
| `$$` | A literal dollar sign |

## 7. EV model

| Parameter | Flag | In a preset | Built-in default |
|---|---|---|---|
| Battery capacity | `--battery` | `battery` | 60 kWh |
| Starting state of charge | `--soc` | `soc` | 20% |
| Maximum power accepted | `--max-power` | `maxPower` | none; the connector's maximum applies |
| Target state of charge | `--target-soc` | `targetSoc` | 100% |
| Charge curve | `--curve` | `curve` | `standard` |

Precedence: flags on `plug`, then the preset named by `--ev`, then the charger entry's default `ev`, then the built-in defaults. Each level replaces only the parameters it gives.

### Charge curve

A charge curve says what share of its maximum power the EV accepts at each state of charge. It is a list of points joined by straight lines.

- The curve belongs to the EV. Delivered power is the lowest of the connector's maximum, the EV's maximum times the curve, and any active charging profile limit. An EV with no maximum of its own takes the connector's maximum as its own.
- A fast-charging EV on a slower connector therefore charges at the connector's full power for as long as its curve stays above that, as real ones do.
- Charging ends when the target is reached.
- There are no charging losses: the energy on the charger's meter equals the energy added to the battery.

Built-in curves:

| Name | Shape |
|---|---|
| `standard` | 100% up to 80% state of charge, then falling to 10% at 100%. The default |
| `dc-fast` | 30% at 0%, rising to 100% at 10%, held to 50%, falling to 28% at 80% and 7% at 100% |

An EV preset names a built-in curve or gives its own points as pairs of state of charge and power share:

```yaml
evs:
  mycar:
    maxPower: 150kW
    curve:
      - [0%, 50%]
      - [20%, 100%]
      - [60%, 100%]
      - [100%, 10%]
```

A curve must start at 0% and end at 100% state of charge, and its power share must stay above 0%, so that an EV can always reach its target. `plug --curve` accepts the names of built-in curves only.

## 8. Charger behavior

### Lifecycle

| Trigger | Simulates | What the CSMS sees |
|---|---|---|
| `start` | Power on | `BootNotification`, then `StatusNotification` for each connector |
| `stop` | Orderly shutdown | Active transactions end with `StopTransaction` (reason `Other`), then the connection closes. If the CSMS cannot be reached, the message is kept and sent after the next start |
| `kill`, a crash, or the machine losing power | Power cut | The connection drops with no message. On the next start the charger boots and sends `StopTransaction` with reason `PowerLoss`, the last saved meter reading and the time of that reading |
| `exec ... offline` | Network loss | The connection drops. Charging continues, and transaction messages are queued and replayed in order on `online` |

- A charger that starts and finds a transaction still open in its saved state was not shut down in an orderly way, whatever the cause, and reports that transaction with `PowerLoss`. No promise is made that a machine shutdown is orderly: Linux and macOS give a process a moment to finish, in which plugyard ends the transactions properly, and a background site on Windows gets none.
- The EV stays plugged in across a stop or a power cut, with its state of charge. After the start the connector reports `Finishing` until the EV is unplugged or a new transaction starts. No transaction starts by itself, even with `startOn: plug`.
- A charger with declared state powers on in it, whatever was saved (section 6). An EV it declares is a new arrival, and that one does start a transaction with `startOn: plug`.
- Messages still owed to the CSMS are saved, and are sent in order after the next boot, before anything new.

### Connection

- The charger asks for the `ocpp1.6` WebSocket subprotocol. If the CSMS does not select it, the charger logs a warning and carries on.
- If the CSMS answers `BootNotification` with `Pending` or `Rejected`, the charger sends nothing else and repeats `BootNotification` after the interval the CSMS gave.
- The heartbeat interval is the one in the `BootNotification` answer, or the `HeartbeatInterval` configuration key when the answer gives none.
- When the connection is lost or cannot be made, the charger keeps retrying, waiting 1 second at first and doubling up to 30 seconds, and boots again once connected.

### Transactions

- With `startOn: tap`, a transaction starts after plug-in and an accepted tag, in either order, and stops on a second tap of the same tag, on unplug, or on a remote stop.
- When a tag is accepted before an EV is plugged in, the connector reports `Preparing` and waits for the number of seconds in the `ConnectionTimeOut` configuration key (default 60). If no EV arrives it returns to `Available` and forgets the tag.
- A different tag presented during a transaction is sent to the CSMS with `Authorize`. It stops the transaction only if it is accepted and has the same `parentIdTag` as the tag that started it; otherwise it is logged and ignored.
- If the CSMS answers `StartTransaction` with a tag status other than `Accepted`, the charger stops the transaction at once with reason `DeAuthorized`. Setting the `StopTransactionOnInvalidId` configuration key to `false` turns this off.
- With `startOn: plug`, a transaction starts on plug-in using `startTag`. A tap can still stop it, under the same rules, as can unplugging.
- A connector is `Finishing` when its transaction has ended and the EV is still plugged in, however the transaction ended. An accepted tap or a remote start begins a new transaction there, with no need to unplug: the connector reports `Preparing` and then `Charging`, since OCPP 1.6 has no step from `Finishing` to `Charging`. A rejected tag leaves it `Finishing`.
- A new transaction on an EV that is already at its target starts all the same, and `onEvFull` applies at once: by default it ends with no energy delivered.
- When the EV reaches its target, `onEvFull` decides between `StopTransaction` followed by `Finishing`, and `SuspendedEV` with the transaction left open.
- `StopTransaction` reasons: `Local` for a tap, `EVDisconnected` for an unplug, `Remote` for a remote stop, `DeAuthorized` as above, `SoftReset`, `HardReset` and `Reboot` for those, `UnlockCommand` for `UnlockConnector`, `PowerLoss` after a power cut, and `Other` when the EV is full or the connector faults, since OCPP 1.6 has no reason for either.
- When a charging profile limits a connector to zero during a transaction, the connector reports `SuspendedEVSE` and returns to `Charging` when the limit rises. The transaction stays open.

### Metering

- Each connector has a meter register in Wh that only counts up. It is not reset between transactions; `meterStart` and `meterStop` are readings of it.
- During a transaction the charger sends `MeterValues` every `MeterValueSampleInterval` seconds (default 60) with the measurands listed in the `MeterValuesSampledData` configuration key.
- Supported measurands: `Energy.Active.Import.Register` (Wh), `Power.Active.Import` (W), `SoC` (Percent), and `Power.Offered` (W) and `Current.Offered` (A), which report what the connector offers the EV under the charging profiles in force. The default is the first two. A model of a DC charger adds `SoC` to `settings.meterValues` in its Chargerfile; an AC charger cannot know the state of charge.
- `StopTransaction` carries `transactionData` with the measurands in the `StopTxnSampledData` key, sampled at the start and the end of the transaction. The default is `Energy.Active.Import.Register`. Setting the key to empty sends no `transactionData`.
- Meter readings are saved to disk at the `meterSaveInterval` setting (default `5s`) during a transaction. It bounds the energy a power cut loses from the `meterStop` reported afterwards, as on a real meter.

### CSMS-initiated operations

Handled automatically with no user action:

| Request | What the charger does |
|---|---|
| `RemoteStartTransaction` | Behaves as after an accepted tap: starts a transaction if an EV is plugged in, and otherwise reports `Preparing` and waits `ConnectionTimeOut` seconds for one. With no connector named it picks one with an EV waiting, then one that is `Finishing`, then the lowest-numbered free one. `Rejected` when no connector is free; one that is `Finishing` is free. With `AuthorizeRemoteTxRequests` set to `true` (default `false`) it sends `Authorize` for the tag first |
| `RemoteStopTransaction` | Stops the transaction with reason `Remote`. `Rejected` for a transaction ID it does not have |
| `Reset` | Ends transactions with `StopTransaction`, reason `SoftReset` or `HardReset`, then reboots: it is away for about a second and boots again. A soft reset closes the connection properly; a hard reset drops it |
| `GetConfiguration` | Reports the keys asked for, or all of them, each with its value and whether it is read-only |
| `ChangeConfiguration` | Changes a key at once and saves it. `Rejected` for a read-only key or a value that does not fit, such as text for a number. `NotSupported` for a key the charger does not have |
| `ChangeAvailability` | Makes a connector `Unavailable` or available again. A connector in a transaction answers `Scheduled` and becomes `Unavailable` when the transaction ends. Connector 0 means the charger and all its connectors. Availability is saved |
| `UnlockConnector` | Ends a transaction on the connector with reason `UnlockCommand` and answers `Unlocked`. The EV stays until it is unplugged |
| `ClearCache` | Empties the authorization cache |
| `DataTransfer` | `Accepted` for the vendor IDs the Chargerfile lists under `dataTransfer`, `UnknownVendorId` otherwise |
| `TriggerMessage` | Sends the `BootNotification`, `Heartbeat`, `MeterValues` or `StatusNotification` asked for. For `FirmwareStatusNotification` and `DiagnosticsStatusNotification` it sends where the update or the upload stands, or `Idle` |
| `UpdateFirmware`, `GetDiagnostics` | Described under Firmware and diagnostics |

- Requests of Local Auth List Management and Reservation are answered with the error `NotSupported`.
- `SetChargingProfile`, `ClearChargingProfile` and `GetCompositeSchedule` are handled as well, as described under Charging profiles.
- A request whose payload cannot be read is answered with the error `FormationViolation`, and one the charger does not know with `NotImplemented`.
- Read-only keys: `NumberOfConnectors`, `SupportedFeatureProfiles`, `GetConfigurationMaxKeys`, and the four that describe charging profiles (below).

### Charging profiles

A charging profile is a limit over time that the CSMS puts on charging. This section describes OCPP 1.6. See [Smart Charging in OCPP 2.0.1](#smart-charging-in-ocpp-201) for 2.0.1 behavior.

| Request | What the charger does |
|---|---|
| `SetChargingProfile` | Installs the profile, in place of one with the same ID or with the same purpose and stack level on that connector. The new limit applies at once and is saved |
| `ClearChargingProfile` | Removes the profiles that match every field given: ID, connector, purpose, stack level. With no field it removes all. `Unknown` when none matched |
| `GetCompositeSchedule` | Reports the limit that results from all profiles, from now for the duration asked (at most 7 days), in W or in A (W when no unit is asked). Connector 0 reports the charger as a whole |
| `RemoteStartTransaction` with a `chargingProfile` | The profile must be a `TxProfile`; it is installed when the transaction starts |

Which profile decides:

- `TxProfile` is for one running transaction on one connector. It is `Rejected` when the connector has no transaction, or when it names another transaction. It is removed when its transaction ends.
- `TxDefaultProfile` applies to every transaction. One installed on a connector overrides one installed on connector 0.
- A `TxProfile` overrides a `TxDefaultProfile`.
- Within one purpose on one connector, the profile with the highest stack level that has something to say at that moment decides, whatever its limit. A profile says nothing before its start, after its `duration`, and outside `validFrom` to `validTo`.
- `ChargePointMaxProfile` is installed on connector 0 only and caps the result. Its limit is shared equally by the connectors that are charging: 30 kW with two connectors charging gives each 15 kW. A share an EV does not use is not passed on to the other connectors.
- The connector's `maxPower` and the EV still apply: delivered power is the lowest of all of them.

Schedules:

- All three kinds are supported. `Absolute` starts at `startSchedule`, or when the profile is installed if it has none. `Relative` starts when the transaction starts. `Recurring` repeats from `startSchedule` every day or every week.
- Schedules follow the real clock, whatever `--speed` is, like every other protocol timer. A period that starts at 3600 starts one real hour in.
- A limit in W is used as given. A limit in A is turned into power with the profile's `numberPhases` when it gives one, otherwise the Chargerfile's `phases`, and the Chargerfile's `voltage`.
- Only a limit of zero suspends charging. `minChargingRate` is accepted and ignored.

Limits, readable by the CSMS as read-only configuration keys:

| Key | Value |
|---|---|
| `ChargeProfileMaxStackLevel` | 10 |
| `ChargingScheduleAllowedChargingRateUnit` | `Current,Power` |
| `ChargingScheduleMaxPeriods` | 24 |
| `MaxChargingProfilesInstalled` | 20 |

A profile outside these limits, or one that is malformed (no periods, a first period that does not start at 0, periods out of order, a negative limit, an unknown purpose, kind or unit, a `Recurring` profile with no `recurrencyKind`), is answered `Rejected`, and the log says why.

Each time the limit on a transaction changes, the charger's log says so, for example `connector 1: a charging profile limits charging to 11.04kW`.

#### Smart Charging in OCPP 2.0.1

- `SetChargingProfile` installs one schedule in W or A for the charger maximum, a default, or a transaction. `RequestStartTransaction` can supply a transaction profile before the EV plugs in. Absolute and recurring schedules use the real clock. Relative schedules start when the EV is both connected and authorized.
- `GetChargingProfiles` returns the installed profiles in `ReportChargingProfiles` messages, grouped by EVSE and source. An omitted EVSE searches every scope. EVSE 0 searches charger-wide profiles. `ClearChargingProfile` removes matching profiles immediately.
- The charger uses the highest active stack within each purpose. A transaction profile takes precedence over a default, and the charger-wide maximum is shared equally across charging EVSEs. The charger evaluates power in the same core as 1.6. An amp limit uses the Chargerfile supply, with `numberPhases` able to reduce the modeled phase count.
- `GetCompositeSchedule` looks ahead for an EVSE or the whole charger (EVSE 0), up to seven days in W or A. The forecast treats an available idle EVSE as starting a transaction on its default profile. An EVSE with alternate connectors contributes one share.
- With the default transaction boundaries, a zero limit suspends charging and the EV can resume on the same transaction. The chosen `EnergyTransfer` boundaries can delay the start or end the transaction at a zero limit. A significant change during ongoing charging is reported as `ChargingRateChanged`. The CSMS can change the threshold through `SmartChargingCtrlr.LimitChangeSignificance`, which defaults to 10 percent.
- Charger-wide and default profiles survive a restart or power loss on the same OCPP version. Transaction profiles end with their transaction. Start with a fresh collection of profiles when the model switches OCPP versions.
- The Device Model exposes the installed count and capacity of 20 profiles, up to 24 periods per schedule and stack levels 0 through 10. ISO 15118 negotiation and `NotifyChargingLimit` for externally imposed limits have their own scope. [ADR 0013](adr/0013-share-smart-charging-across-ocpp-versions.md)

### Firmware and diagnostics

This section describes OCPP 1.6 Firmware Management. A firmware update is acted out: the charger reports the statuses a real charger reports and fetches no file, so its `location` can be any address. A diagnostics upload is real: the charger sends its log to the `location`. See [firmware and diagnostics in OCPP 2.0.1](#firmware-and-diagnostics-in-ocpp-201) for the 2.0.1 behavior.

**`UpdateFirmware`.** The charger answers, waits for the `retrieveDate`, and then reports with `FirmwareStatusNotification`:

| Status | When | How long |
|---|---|---|
| `Downloading` | At the `retrieveDate`, or at once if that has passed | 10 seconds |
| `Downloaded` | The download is done | Until no transaction is running |
| `Installing` | No transaction is running | 10 seconds |
| `Installed` | The installation is done | |

- After `Installed` the charger reboots: it closes the connection, is away for about a second, and sends `BootNotification` with the new firmware version.
- The new version is the file name of the `location` without its extension: `ftp://host/fw-2.4.1.bin` gives `fw-2.4.1`. It is saved with the charger and shown by `inspect`. From then on it takes precedence over the `firmware` of the Chargerfile, until the charger is removed or reset.
- From `Downloaded` until the installation ends, every connector without a transaction reports `Unavailable` and starts nothing. Transactions that are running are left to end, as the standard recommends.
- The two 10-second steps are shortened by the site's `--speed`. The `retrieveDate` follows the real clock, as charging profile schedules do.
- A new `UpdateFirmware` replaces one that is waiting or downloading. During an installation it is ignored.
- An update does not survive `stop` or `kill`: the charger comes back with the firmware it had.

**`GetDiagnostics`.** The charger answers with a file name, `diagnostics-<charge point ID>-<time>.log`, reports `Uploading`, uploads the file to the `location`, and reports `Uploaded` as soon as the server has taken it, all with `DiagnosticsStatusNotification`.

- The file is the charger's own log: the lines `plugyard logs <charger>` shows, events and OCPP messages, as far back as the site's log files go. `startTime` and `stopTime` choose the lines; without them the file holds everything.
- The `location` is a directory, and the file is put into it under the name the charger answered with:

  | Location | How the file is sent |
  |---|---|
  | `http://`, `https://` | `PUT <location>/<file name>`. Any `2xx` answer counts as taken |
  | `ftp://` | Passive mode: log in, change to the directory, `STOR <file name>` |
  | `ftps://` | As `ftp://`, encrypted. The connection starts as FTP and turns encryption on with `AUTH TLS` (explicit FTPS), on port 21 unless the location names one. With port 990 in the location it is encrypted from the first byte (implicit FTPS). The connection for the file is encrypted too |
  | `sftp://` | Over SSH, on port 22 unless the location names one. The path is taken from the root of the server, and the directory has to exist |

- A user name and a password in the location (`ftp://user:password@host/dir/`) are used to log in: as HTTP Basic authentication, or as the FTP or SFTP login. Without them FTP and SFTP log in as `anonymous`. SFTP logs in with a password only, since a location cannot carry a key.
- The certificate of an `https://` or `ftps://` server is checked. `uploads: { insecureSkipVerify: true }` in the site file, or `--upload-insecure-skip-verify` on `run`, turns the check off, for a server with a self-signed certificate. An upload that fails on the certificate says so and names the setting.
- The key of an `sftp://` server is taken as it is, as most chargers do: SSH has no certificate authorities, and a `GetDiagnostics` request has no place for a key. The charger's log shows the key's fingerprint for every upload. The password is left out of the charger's events; it does show in the logged OCPP message that carried it.
- When the upload cannot be made, the charger reports `UploadFailed`, and its log says why: the server cannot be reached, it refused the login or the file, the location uses something other than `http`, `https`, `ftp`, `ftps` or `sftp`, or the location is a machine the charger may not upload to. One attempt may take 60 seconds.

**Where a charger may upload to.** The CSMS chooses the `location`. Without a limit, a CSMS that is hostile or has been broken into could make the machine plugyard runs on connect to any address that machine can reach, such as the internal services of a network.

| Location | Allowed |
|---|---|
| The machine the CSMS is on | Always. This gives the CSMS no reach it did not have |
| A host listed in `uploads.allow` of the site file, or given with `--allow-upload` to `run` | Yes |
| A link-local address (`169.254.0.0/16`, `fe80::/10`), where the metadata of cloud machines is served, and `fd00:ec2::/32` | Never, whatever is listed |
| Anything else | No |

- "The machine the CSMS is on" is the address the charger's connection to the CSMS goes to. When the CSMS is on a loopback address, every loopback address counts: `localhost`, `127.0.0.1` and `::1`. So a CSMS and a file server on the developer's own machine need no setting.
- The check is made on the address that is connected to, after the host name has been looked up, and on every connection of the upload: the one an HTTP redirect leads to, and the second connection an FTP server asks for. A name that points somewhere else at the moment of the upload does not get around it.
- A host allowed by name is allowed under that name only, and an address under that address only.
- A refused upload connects to nothing. The charger's log names the host and the line that would allow it.
- Uploads do not go through an HTTP proxy set in the environment, since the check has to see where the upload really goes.
- When the charger reaches its CSMS through a proxy, the proxy's machine is the one that counts.
- A charger started with `run --rm`, which keeps no log, and a period with no lines, give a file of one line that says so.

**Failures.** `exec <charger> fail <step>` makes the next step of that kind fail:

| Step | The charger reports | Then |
|---|---|---|
| `download` | `DownloadFailed` in place of `Downloaded` | Keeps its firmware, does not reboot |
| `install` | `InstallationFailed` in place of `Installed` | Keeps its firmware, does not reboot, connectors are available again |
| `upload` | `UploadFailed` in place of `Uploaded` | Nothing is sent to the `location` |

- A failing download or upload is tried again as often as the `retries` of the request say, `retryInterval` seconds apart, and the failure is reported once, after the last attempt. With no `retries` it is tried once. The log shows every attempt.
- `fail` stays set until that step has failed, or the charger is powered off. It then is spent: the next update goes through.
- A request with no `location` is answered with the error `PropertyConstraintViolation`.

#### Firmware and diagnostics in OCPP 2.0.1

`UpdateFirmware` simulates download and installation with the same step durations and version naming as 1.6. Retrieval and installation dates follow the real clock. When installation is due, active transactions finish and idle connectors become unavailable to new ones. A signed request includes both signing fields. Plugyard simulates successful signature verification, and `exec <charger> fail signature` exercises the `InvalidSignature` path. After a successful installation, the charger reports `InstallRebooting`, boots with the new firmware version and reason `FirmwareUpdate`, and reports `Installed` after the CSMS accepts the boot.

`GetLog` with `DiagnosticsLog` uploads the charger's own log, with optional oldest and latest timestamps. `SecurityLog` is rejected. Uploads use the same destination policy and HTTP(S), FTP, FTPS, and SFTP transports as 1.6. For HTTP(S), a path ending in `/` receives the generated filename. A complete upload URL is used as supplied, including its query. `OCPPCommCtrlr.FileTransferProtocols` lists the supported transports.

`FirmwareStatusNotification` and `LogStatusNotification` carry the request ID, and the CSMS can query progress with `TriggerMessage`. Replacing an active log upload cancels it and reports `AcceptedCanceled` with the canceled request's ID. `exec <charger> fail download`, `fail install`, and `fail upload` exercise the corresponding failure statuses. Updates and uploads continue across a WebSocket disconnect, and the charger may repeat a notification whose acknowledgement was lost. Stopping or killing the charger discards unfinished work, and the installed firmware version remains in saved state. [ADR 0016](adr/0016-simulate-firmware-and-upload-charger-diagnostics.md)

### Failures

Failures are caused on purpose, with actions, so that a CSMS can be tested against them.

**Faults.** `exec <charger> fault <kind>` accepts `ground-failure`, `over-current`, `over-voltage`, `under-voltage`, `high-temperature`, `connector-lock-failure`, `ev-communication-error`, `power-switch-failure`, `power-meter-failure`, `internal-error`, `reader-failure`, `weak-signal`, `local-list-conflict`, `reset-failure`, `other`. OCPP 1.6 native codes such as `GroundFailure` also work.

- `reader-failure`, `weak-signal`, `local-list-conflict` and `reset-failure` keep charging by default. Override the default with `--keeps-charging`, `--stops-charging` or `stopsCharging` in a file or API body.
- A stopping fault ends transactions at the addressed place with OCPP reason `Other`. The CSMS sees `Faulted`. A non-stopping fault carries the native error code with the current OCPP status.
- `fault` and `clear` with no address affect the whole charger. OCPP 1.6 reports this on its native connector 0.
- A fault is saved, and is reported again when the charger next boots.

**Network loss.** The charger cannot tell why the CSMS is out of reach, so it behaves the same whatever the cause: charging continues, transaction messages queue in order, and after reconnecting it boots and sends them before anything new.

- `exec <charger> offline` takes the connection down until `online`. `--for 30s` brings it back after that time, which is real time, whatever the `--speed` of the site.
- When the CSMS goes away by itself, the charger retries by itself, as described under Connection.
- A tap while offline is refused, since the tag cannot be authorized, unless one of two standard keys allows it. `AllowOfflineTxForUnknownId: true` accepts any tag. `AuthorizationCacheEnabled: true` has the charger remember what the CSMS said about each tag and accept the ones it accepted; the cache is saved, and `ClearCache` empties it. Both are `false` by default.
- Stopping a transaction while offline always works.
- `offline` is not remembered across `stop` and `start`. A charger that is to stay away says so in its declared state: `state: { connection: offline }` (section 6).

**Answers that are errors.** A `StartTransaction`, `StopTransaction` or `MeterValues` that the CSMS answers with an error is sent again after `TransactionMessageRetryInterval` seconds (default 60) times the number of attempts so far, up to `TransactionMessageAttempts` attempts (default 3), and is then dropped. Messages behind it wait, so their order is kept. An answer to `StartTransaction` that cannot be read counts as an error. Other messages are not sent again.

**Reboot.** `exec <charger> reboot` does what a soft reset does, with reason `Reboot`.

### Time

`--speed N` (or `speed:` in the site file) multiplies the rate of EV charging and energy accumulation. Protocol timers such as heartbeat and meter value intervals run in real time, as do charging schedules, and message timestamps use the real clock. At `--speed 60` an hour of charging takes a minute.

### OCPP 2.0.1

Set `ocpp: 2.0.1` in a Chargerfile. The charger negotiates `ocpp2.0.1` on WebSocket. For security profile 2, use a `wss://` CSMS URL and set its `password` for Basic authentication with the charge point ID. A site can mix versions and share a scenario that addresses each charger with `evse:`.

The adapter supports boot, heartbeat, reset, Device Model reports and variables, typed authorization, transaction events, remote start and stop, message triggering, cable unlock, per-connector status, scheduled availability, meter values, fault events and DataTransfer. Authorization for a new tagged charge uses the CSMS. A model using `startOn: plug` can omit `startTag` to use `NoAuthorization`, including during a disconnect. OCPP 2.0.1 accepts tags up to 36 characters and uses the types Central, eMAID, ISO14443, ISO15693, KeyCode, Local, MacAddress and NoAuthorization.

The charger assigns a string transaction ID and retains it across replay. After a power cut it closes any interrupted transaction at the last saved meter reading. The adapter also supports [smart charging](#smart-charging-in-ocpp-201) and [firmware and diagnostics](#firmware-and-diagnostics-in-ocpp-201).

Use Plugyard names under `settings` for behavior that the simulation acts on. The charger exposes the corresponding Device Model variables to the CSMS. It also builds its ChargingStation, EVSE and Connector components from the model. For example:

```yaml
ocpp: 2.0.1
settings:
  txStartPoints: [EVConnected]
  txStopPoints: [EVConnected]
  meterValueSampleInterval: 1m
  alignedMeterInterval: 15m
ocppConfig:
  - component: VendorCtrlr
    variable: Mode
    evse: 2
    value: eco
```

Both transaction point settings default to `PowerPathClosed` and accept `EVConnected`, `Authorized`, `PowerPathClosed` and `EnergyTransfer`. A CSMS can change them with `SetVariables`. Sampling uses `startMeterValues`, `meterValues` and `stopMeterValues` for transaction events. The separate clock-aligned meter uses `alignedMeterInterval` and `alignedMeterValues`. A passthrough variable has a component name, variable name and value. It can also specify `evse`, `connector`, `componentInstance` and `variableInstance`. The CSMS can read and write its `Actual` value. [Transaction and recovery design](adr/0012-recover-ocpp-201-transactions-after-power-loss.md)

## 9. Running and saved state

- There is no daemon. The `site up` process owns its chargers. Other commands find that process and talk to it over a local socket: a Unix domain socket file per running site, in the data directory (see ADR 0004).
- A site does not start by itself after a reboot; run `plugyard site up -d` again.
- `site stop`, `site start` and `site ls -a` depend on saved state: a stopped site has no process, so its chargers exist only on disk.
- The implicit site of `plugyard run` is saved in the same way, unless `--rm` is given.
- State is stored in one SQLite database per site, in a per-user data directory: `%LOCALAPPDATA%\plugyard` on Windows, `~/.local/share/plugyard` on Linux, `~/Library/Application Support/plugyard` on macOS.
- The database is accessed through a pure-Go SQLite driver so that all platforms build without a C compiler.
- The `PLUGYARD_DATA_DIR` environment variable overrides the data directory. Socket paths are limited to about 100 characters, so a data directory with a very long path is refused with a message saying so.

Scale:

- One site of 2,000 chargers is a tested size. Each charger is a few lightweight threads of one process and one connection.
- Measured with the project's scale test, in which the site and a test CSMS share one process: 2,000 chargers were all online after about 1 second, each completed a transaction with meter values within 3 seconds, and all shut down in an orderly way in under half a second. The process had taken about 300 MB from the system on Linux and under 400 MB on Windows.
- The same test runs with 200 chargers on every change, and with 2,000 before a release (`PLUGYARD_SCALE=2000`).

Saved per charger:

- Its name
- A snapshot of the model and site-file settings it was created from, with its declared state
- Configuration keys and their current values
- Installed charging profiles
- Meter reading per connector
- Connector status and the open transaction, if any
- Messages queued while offline
- Authorization cache, if enabled
- Faults, and connectors the CSMS made unavailable

A CSMS password is never saved. It is read again from where it came from whenever a site starts: the site file for a site, and the `PLUGYARD_CSMS_PASSWORD` environment variable for a charger started with `plugyard run`.

Write timing: configuration, charging profile and transaction changes, and messages queued for the CSMS, are written immediately. Meter readings are written every `MeterSaveInterval` seconds and at each transaction event. Chargers that save at the same moment are written together.

When files and saved state disagree, `site up` and `run` settle it:

| Edit | Effect |
|---|---|
| Vendor, model name or firmware version | Applied. The next `BootNotification` carries the new values, as after a firmware update. A firmware version installed by `UpdateFirmware` takes precedence over the file |
| Connector type or maximum power, behavior settings, CSMS URL, default EV | Applied |
| A configuration key | The file wins, unless the CSMS changed that key; then saved state wins |
| Declared state | Applied, with no confirmation. The file wins over saved state at this and every later power-on, until the next `site up` reads the file again |
| The number of connectors | The charger's saved state is reset, after confirmation. It keeps its name |
| A charger removed from the site file | The charger and its saved state are deleted, after confirmation |

- Confirmation: the affected chargers are listed and `Reset these 3 chargers? [y/N]` is asked. Anything but yes stops the command with nothing changed and nothing started.
- `-y, --yes` skips the question. Without a terminal to ask on, the command fails with exit code `1` and names that flag.
- A charger that has never run has no state to lose and needs no confirmation.
- `--reset` on `site down` returns the whole site to the files.

## 10. Scenarios

```yaml
name: commute
steps:
  - at: 0s
    charger: "FAST-*"
    do: plug
    evse: 1
    ev: longrange
  - at: 5s
    charger: "FAST-*"
    do: tap
    evse: 1
    tag: 04A1B2C3
    type: ISO14443
  - at: 10m
    charger: FAST-003
    do: fault
    kind: ground-failure
  - at: 30m
    charger: "FAST-*"
    do: unplug
    evse: 1
```

A scenario is a name and a list of steps. A step has three required fields:

| Field | Meaning |
|---|---|
| `at` | When the step runs, counted from the start of the run: `0s`, `30s`, `10m`, `1h30m` |
| `charger` | A charge point ID, a name, or a pattern, as for `exec` |
| `do` | The action |

What a step can do, with the options that go with it:

| `do` | Options | Same as |
|---|---|---|
| `plug` | `evse`, `connector`, `ev`, `battery`, `soc`, `maxPower`, `targetSoc`, `curve` | `exec <charger> plug` |
| `unplug` | `evse`, `connector` | `exec <charger> unplug` |
| `tap` | `tag` (required), `type`, `evse`, `connector` | `exec <charger> tap <tag>` |
| `fault` | `kind`, `info`, `vendorCode`, `stopsCharging`, `evse`, `connector`. Native `code` is accepted in place of `kind` | `exec <charger> fault <kind>` |
| `clear` | `evse`, `connector` | `exec <charger> clear` |
| `stop-transaction` | `evse`, `connector` | `exec <charger> stop` |
| `unlock` | `evse`, `connector` | `exec <charger> unlock` |
| `offline` | `for`, in scenario time | `exec <charger> offline`, where `--for` is real time |
| `online`, `reboot` | | `exec <charger> online`, `reboot` |
| `fail` | `step` (required): `download`, `install`, `upload` or `signature` (2.0.1) | `exec <charger> fail <step>` |
| `stop`, `start`, `restart`, `kill` | | `plugyard stop <charger>` and so on |

- Steps are written in the order they run. A step whose `at` is earlier than the step above it is an error. Steps with the same `at` run one after the other, in file order.
- Unknown fields, and an option on an action it does not apply to, are errors. Every problem in the file is reported at once.
- There are no assertions, conditions or loops.

### Running a scenario

- A scenario runs against a site that is already up: the one named with `-s`, or the only one running. With several running and no `-s`, the command stops and says so. Patterns match only chargers of that site.
- Every time in a scenario is scenario time: a step's `at`, and the `for` of an `offline` step. A scenario runs at the speed of its site. Against a site at `--speed 60`, a step at `30m` runs after 30 seconds, when the EVs have charged for 30 minutes, and `for: 2m` keeps the charger away for two real seconds. `--speed N` on `scenario run` gives the run a speed of its own (see ADR 0008).
- An `offline` step prints both times when the speed is not 1: `offline --for 2m0s (2s at speed 60)`. A real time of a millisecond or more is rounded to the millisecond. At speed 1 the time is sent as written.
- In an outage that short, a charger queues only what the scenario makes it send: `MeterValues` and `Heartbeat` run on real-time timers. For an outage that lasts a real time, such as one the CSMS must notice after five minutes, run at speed 1, or use `exec <charger> offline --for` beside the run.
- Each step prints what `exec` prints: one line per charger, and a count when there are several. `--format json` prints one object per charger and step, with `step`, `at` and `do` added to the fields `exec` gives.
- A step that fails on a charger, or matches no charger, does not stop the run. Every failure is reported. `--fail-fast` stops at the first step that failed.
- As for `exec`, a tag the CSMS rejects is an outcome and not a failure.
- The site's process carries out the run (see ADR 0021). Ctrl+C in `scenario run` cancels it, and closing the terminal lets it continue. The site keeps running either way.
- A run stays active until its last step, and the site's process stays up with it, even while every charger is off. When the run ends with no charger powered, the site ends, as after `plugyard stop`. Removing the last charger ends the site and its runs at once.
- A site can have several runs at once. Each has an ID, which `scenario ps` lists. `scenario run -d` prints the ID and returns.
- `scenario attach <run>` prints everything the run has done and follows it, with the output and exit codes of `scenario run`. Ctrl+C there only stops following, with exit code `0`.
- `scenario cancel <run>` ends a run before its next step. A step that is under way gets up to five seconds to finish. Actions already sent are not undone.
- A run ends as `finished`, `stopped` (by `--fail-fast`), `cancelled` or `interrupted` (its site stopped). A site remembers its last 20 ended runs in memory, until it stops. Runs do not resume when a site starts again.
- A site started by a version before 1.3.0 cannot carry out a run. The command says to stop the site and start it again.

Exit codes: `0` when every step ran and every action succeeded; `1` when an action failed, a step matched no charger, or the run was interrupted; `2` when the file has a mistake.

### Trying steps while writing one

- `plugyard scenario validate <file>` checks the file and prints the plan: each step's number, time, charger and action. Nothing is sent to a charger. When a site is named with `-s`, or exactly one is running, the plan also says how many of its chargers each step would act on, and marks a step that matches none.
- `plugyard scenario run <file> --step N` runs one step now.
- `--from N` and `--to N` run a part of the scenario. The part starts at once, and keeps the gaps between its own steps.

## 11. Logs

- Two kinds of timestamped line per charger: events (connected, transaction started, fault) and raw OCPP messages in each direction.
- Each line is a timestamp, the charge point ID, a marker and the text. The marker is `|` for an event, `>` for a message sent to the CSMS and `<` for a message received from it.

```
2026-01-02T15:04:05.000+01:00 CP-1 | accepted by the CSMS
2026-01-02T15:04:05.010+01:00 CP-1 > [2,"7","Heartbeat",{}]
2026-01-02T15:04:05.020+01:00 CP-1 < [3,"7",{"currentTime":"2026-01-02T14:04:05.015Z"}]
```

Where the log is kept:

- One log per site, in plain files beside the site's database. It is not stored in the database.
- It is written whether the site runs in the foreground or the background. A foreground site prints the same lines to its terminal as well.
- The log is capped. The current file is rotated when it reaches `maxSize`, and at most `files` files are kept, so the log holds the newest `maxSize` x `files` at most: 30 MB by default. The site file's `log` setting changes the cap.
- The log outlives a stop, and is deleted with the saved state by `site down --reset` and by `rm` of a charger started with `plugyard run`.
- A charger started with `run --rm` keeps no log.

Reading it:

| Command | Shows |
|---|---|
| `plugyard logs <charger>` | The lines of one charger, or of every charger matching a pattern |
| `plugyard site logs` | The lines of every charger of a site |

| Flag | Effect |
|---|---|
| `-f`, `--follow` | Keep showing new lines. Following ends on Ctrl+C, or by itself when the site stops, as `docker logs -f` does |
| `--events` | Only events, no OCPP messages |
| `--since <when>` | Only lines from that moment on: how long ago (`10m`, `2h`) or a time (`2026-01-02T15:04:05Z`) |
| `--tail N` | Only the last N lines. The default is everything still in the files |
| `--format json` | One object per line |

- Both commands work while the chargers are stopped.
- A JSON line has `time`, `chargePointId`, `kind` (`event`, `sent` or `received`) and `text`. A line that is an OCPP message also has `message`, the message as JSON, so that a script can read the action or the payload without parsing text.

```json
{"time":"2026-01-02T15:04:05.010+01:00","chargePointId":"CP-1","kind":"sent","text":"[2,\"7\",\"Heartbeat\",{}]","message":[2,"7","Heartbeat",{}]}
```

## 12. Getting started, editor support and AI agents

`plugyard init` writes three files into the current directory, or the one named: `site.yaml` with three chargers, the `Chargerfile` they are made from, and `scenario.yaml`, a sample scenario.

- `plugyard site up` works on them as they are. The chargers connect to the `CSMS_URL` environment variable, or to `ws://localhost:9000/ocpp` when it is not set. `--csms <url>` writes an address into the site file instead.
- A file that exists is never overwritten: `init` stops and writes nothing. `--force` overwrites.
- It ends by printing the next commands to run.

### AI agents

AI agents, such as coding assistants that run commands for a user, are a third kind of user. Three things are made for an agent that has a shell where plugyard runs:

| What | Where | For |
|---|---|---|
| The guide | `llms.txt` at the root of the repository, and built into the program: `plugyard agents guide` prints it | An agent that has plugyard and needs to know how to drive it: the rules that keep a session from hanging, a complete first session, how to read the output |
| The pointer to it | The last line of `plugyard --help`: `AI agents: run "plugyard agents guide" for a guide written for you.` | An agent reads the help first |
| The skill | `skills/plugyard/SKILL.md` in the repository | An agent working in a project that uses plugyard, which would not know of plugyard otherwise |

- The guide matches the installed version. `plugyard agents guide` and `plugyard agents` print the same text. Its first session is run by the tests as it is written, and every command it names is checked to exist.
- The guide names every command, every action, every setting of the three file types and every tool the API serves over MCP, and says what plugyard does not do and how to run it in a container. The tests fail when one is added and the guide is not told, since what the guide does not name an agent does not look for.
- The skill is short on purpose: its description, which is what makes an agent pick it up, the few rules that do not change between versions, and a pointer to the bundled guide.
- `plugyard agents skills [directory]` installs the skill into a project. `plugyard init --agents` can also write the starter files. Both install with the skills tool (`https://skills.sh`), by running `npx skills add Amraa1/plugyard` there. That tool knows where each agent keeps its skills and asks which agents to install for.
  - It needs Node.js for `npx`. When `npx` is not found, nothing is written, and the message says to install Node.js or to copy the skill by hand.
  - The command is printed before it runs. Without a terminal it is run as `npx --yes skills add Amraa1/plugyard --yes`, so that nothing asks.
  - In a folder that already has the starter files, `--agents` installs only the skill and leaves the files alone.
  - plugyard does not write the skill itself.
- Plain `plugyard init` names `plugyard init --agents` among the next commands.
- An agent with no shell where plugyard runs, such as one on a developer's machine while plugyard is on a staging server, uses the tools the API serves over MCP (section 14).

JSON schemas for the three file types are in the repository under `schemas/`, and inside the program:

| File type | Schema | Printed by |
|---|---|---|
| Chargerfile | `schemas/chargerfile.schema.json` | `plugyard schema chargerfile` |
| Site file | `schemas/site.schema.json` | `plugyard schema site` |
| Scenario file | `schemas/scenario.schema.json` | `plugyard schema scenario` |

- An editor with YAML schema support completes settings and marks mistakes when a file's first line names its schema: `# yaml-language-server: $schema=https://raw.githubusercontent.com/Amraa1/plugyard/main/schemas/site.schema.json`. The files `init` writes have that line.
- A schema catches misspelled settings, missing required ones and wrong values. The program's own check (`site validate`, `scenario validate`) remains the full one: it also reads the Chargerfiles a site refers to and resolves environment variables.
- The shipped examples and starter files are tested against the schemas, so the two cannot drift apart.

## 13. Distribution

Releases:

- A release is made by pushing a version tag such as `v0.2.0`. GoReleaser then builds the program for Windows, Linux and macOS, each for x86-64 and ARM64, and attaches the six archives, the two Windows installers and a `checksums.txt` to a GitHub Release.
- An archive is named `plugyard_<os>_<arch>`, with `.zip` for Windows and `.tar.gz` for the others, and no version in the name. The latest build of a system therefore has one fixed address, `https://github.com/Amraa1/plugyard/releases/latest/download/plugyard_linux_amd64.tar.gz`, which the install scripts and `plugyard update` rely on.
- Versions follow semantic versioning. Before 1.0, file formats and JSON output may change between minor versions. A tag with a suffix, such as `v0.2.0-beta.1`, is published as a pre-release.
- An installer is named `plugyard_windows_<arch>_setup.exe`.
- The programs and installers are not code-signed.

Ways to install:

| Way | What it does |
|---|---|
| `plugyard_windows_<arch>_setup.exe` | Installs or updates Plugyard for the current user, in the same folder as `install.ps1`, with the launcher and the PATH entry |
| `install.ps1` (Windows), `install.sh` (Linux, macOS) | Downloads the latest stable release for the system, or the one asked for, checks it against `checksums.txt`, and puts the program in the user's folder: `%LOCALAPPDATA%\Programs\plugyard`, which is added to the user's PATH, or `~/.local/bin`. Adds the launcher. Running it again updates |
| `go install github.com/Amraa1/plugyard@latest` | Builds from source with Go |
| By hand | Download an archive from the releases page and unpack it |
| `docker pull amraa1/plugyard` | The container image, on Docker Hub (see below) |

- `PLUGYARD_VERSION` makes the install scripts install that release, such as `v1.3.0-beta.1`, instead of the latest stable one. The download is checked against that release's own `checksums.txt`. When it cannot be downloaded, for example because there is no such version, the scripts say so and leave the installed program alone. Running them without it installs the latest stable release again, also over a newer pre-release.
- `PLUGYARD_INSTALL_DIR` names another folder for the install scripts, and `PLUGYARD_NO_MODIFY_PATH` keeps `install.ps1` from changing the PATH.
- `PLUGYARD_NO_DESKTOP` keeps the install scripts from adding the launcher. `install.sh` also leaves it out on a Linux machine without a desktop.
- Homebrew, Scoop and winget later, on demand.

The desktop launcher ([ADR 0027](adr/0027-install-the-desktop-launcher-from-the-program.md)):

| System | `plugyard desktop add` writes |
|---|---|
| Windows | A Start menu shortcut, and an entry under Installed apps whose uninstall runs `plugyard uninstall` |
| macOS | `~/Applications/Plugyard.app`, which starts the installed program |
| Linux | `plugyard.desktop` and an icon in `$XDG_DATA_HOME` |

- It needs no administrator rights and no internet. It names the full path of the program, which may contain spaces.
- It belongs to one program. Another copy of Plugyard neither changes nor removes it, except with its own `desktop add`.
- `--path` also adds the program's folder to the user's PATH, on Windows.

The Windows installer:

- Asks before it restarts what is running, as `plugyard update` does, and leaves everything as it was when the answer is no.
- `/S` installs without questions and stops with exit code `1` if something is running. `/RESTART` allows the restart. `/D=<folder>`, as the last argument, names another folder.

`plugyard update`:

- Finds the latest release, and stops if the installed version is that one or newer. `--check` only reports.
- A site started by one version cannot be controlled by another, since the channel between them may change. So sites, the API and the Web UI that are running are stopped for the update and started again on the new version:
  - `update` says what is running and how many transactions would end, and asks `Update and restart them? [y/N]`. `-y, --yes` skips the question. Without a terminal to ask on, it changes nothing, exits with code `1` and names that flag. With nothing running it does not ask.
  - The order is: download and check the new program, stop, replace, start again. A download that fails stops nothing.
  - A site is stopped in the orderly way: transactions end with `StopTransaction`. It comes back in the background with the chargers that were powered on, and those send `BootNotification` again. A charger that was stopped stays stopped. A site that ran in the foreground of another terminal comes back in the background.
  - The API comes back on the same address, with the same certificate.
  - The Web UI comes back in the background, without opening the browser. Open tabs need `plugyard ui` or the launcher to connect again.
  - If the program cannot be replaced, what was stopped is started again on the program that is still there.
  - If something does not come back, the update is done all the same. `update` says what did not start, with the command that starts it, and exits with code `1`.
- Downloads the archive for the system it runs on, checks it against the release's `checksums.txt`, and replaces the program. If anything fails, the program that was there stays. The launcher is brought up to date.
- On Windows a running program cannot be deleted, so the old one is renamed and removed the next time plugyard starts.

The container image, `amraa1/plugyard` on Docker Hub:

- It holds the program and nothing else to speak of: no shell and no package manager. It runs as a user that is not root. It exists for `linux/amd64` and `linux/arm64`.
- A release `v0.2.0` is published as `amraa1/plugyard:0.2.0`, `:0.2` and `:latest`. A tag with a suffix, such as `v0.2.0-beta.1`, is published under its own version only. The release workflow builds and publishes it; nothing is published by hand.
- A container runs `plugyard`, with `site up` when nothing else is said. Whatever follows the image's name is given to `plugyard`, so every command and flag works as on the command line.

  | In the container | Holds | Give it |
  |---|---|---|
  | `/site` | The site file `site.yaml` and its Chargerfiles. plugyard starts in this folder | Your own folder, mounted there. Without one, a site of three chargers runs, which connects to `CSMS_URL` and uses `CSMS_PASSWORD` if set |
  | `/data` | Saved chargers, logs and API tokens | A volume. Without one, every new container makes new chargers with meters at zero |
  | Port `7070` | The API, when it is started | A published port, or a reverse proxy |

- What a container is told comes in three ways and no others: the mounted site file, environment variables that the site file reads, and the arguments after the image's name.
- `plugyard site up --api <address>` serves the API for as long as the site runs, so that one container can run both. It is the API of `plugyard api up`, with the same rules. `--api` and `-d` cannot be combined. `plugyard api down` stops that API and leaves the site.
- A token is made in a container of its own that shares the volume: `docker run --rm -v <volume>:/data amraa1/plugyard api token create <name>`. Until one exists, `--api 0.0.0.0:7070` is refused.
- `docker stop` shuts the site down in the orderly way. Transactions end with `StopTransaction` if Docker gives it the time; its default is ten seconds.
- In a container, `plugyard update` changes nothing and names the image to pull, and `plugyard uninstall` says to remove the container with Docker. The image tells plugyard that it is one with the `PLUGYARD_CONTAINER` environment variable.
- `examples/docker/compose.yaml` is a ready setup for a server: the site, the API, the volume, and a restart after a crash or a reboot of the server.
- The overview of the image on Docker Hub is `docker/README.md`. The release workflow sends it there with each release, with the release's version in place of the one its examples pin. A release stands when that step fails, and the step says so.

`plugyard uninstall`:

- Removes what plugyard has on the machine:

  | What | Removed |
  |---|---|
  | The program | Always: the file the command was started from, wherever it is |
  | The folder of the program | Only when it is named `plugyard` and holds nothing else. `%LOCALAPPDATA%\Programs\plugyard` is such a folder; `~/.local/bin` and Go's `bin` folder are not, and stay even when empty |
  | The entry on the user's PATH (Windows) | Only when the folder is removed |
  | The desktop launcher, and opening at sign-in | Only when they open this program |
  | Saved chargers, logs and preferences | The files plugyard wrote in its data directory, unless `--keep-data` is given. The directory itself goes when nothing else is in it |

- Shows this list with full paths and asks `Remove plugyard? [y/N]`. `-y, --yes` skips the question. Without a terminal to ask on, it removes nothing, exits with code `1` and names that flag.
- Stops sites, the API and the Web UI that are running, after the question has been answered with yes. The list it shows names them, and how many transactions would end.
- Takes the program away first. When that fails, for example for lack of permission, nothing else is removed, and the message names the file and says what to do.
- On Windows a running program cannot be deleted, so it is renamed to `plugyard.exe.old`, and a hidden command deletes it, and the folder, a few seconds after plugyard has ended.
- Does not undo `go install`'s module cache, and does not remove the workspace or files that `plugyard init` wrote.
- Saved state and logs are kept.
- `PLUGYARD_RELEASES_URL` points the install scripts and `plugyard update` at another copy of the releases, such as a mirror inside a company network.
- The checksum guards against a damaged download. It does not prove who published the release.

## 14. The HTTP API

The API lets a caller with no shell on the machine act on chargers and read them (ADR 0006). The first users are the developers of apps and dashboards who test against a CSMS on a staging server, where plugyard runs.

### What it offers, and what it never does

It offers the actions of `exec` and what `ps` and `inspect` show. A call does what the command of the same name does, with the same code behind it.

It never does anything else. This is a rule, not a list of what is missing:

- nothing that takes a file path;
- no starting, stopping or removing of sites or chargers;
- no change to where a charger connects;
- no `update`, `uninstall`, `init` or `run`;
- no managing of its own tokens.

Those stay on the command line, because each is a way from "can call the API" to "owns the machine".

### The `api` suite

| Command | Effect |
|---|---|
| `plugyard api up [-d] [--listen <address>] [--tls-cert <file> --tls-key <file>]` | Start serving. In the foreground it prints every call until Ctrl+C; `-d` runs it in the background, as `site up -d` does. |
| `plugyard api down` | Stop serving. Sites and chargers are not touched. |
| `plugyard api status` | Whether it runs, at which address, since when, whether a call needs a token, and whether traffic is encrypted. |
| `plugyard api logs [--charger <ID>] [--tail N]` | The calls received, oldest first. |
| `plugyard api spec` | The description of the API, as an OpenAPI 3 document in JSON. |
| `plugyard api token create <name> [-s, --site <name>] [--read-only]` | Make a token and print it, once. |
| `plugyard api token ls` | List the tokens: name, site, what each can do, when it was made. Never the tokens themselves. |
| `plugyard api token rm <name>...` | Remove tokens. They stop working at once. |

- The API is a process of its own. It serves every charger on the machine, whichever site it belongs to. Sites know nothing of it, and it keeps running while they start and stop: a call sees the chargers there are at that moment, and an empty list when there are none.
- There is one API per user and machine. A second `api up` is refused and says where the first one listens.
- `status`, `logs` and `token ls` take `--format json`.
- `update` stops the API and starts it again on the new version, and `uninstall` stops it (section 13).

### Addresses

| Call | Does | As |
|---|---|---|
| `GET /v1/chargers` | Lists every charger, running or stopped | `ps -a --format json` |
| `GET /v1/chargers/{charger}` | Everything about one charger | `inspect --format json` |
| `GET /v1/chargers/{charger}/wait?state=<state>` | Answers once the chargers are in a state, or the time is up | `wait <charger> <state>` |
| `GET /v1/chargers/{charger}/logs` | The newest lines of the log of chargers | `logs <charger> --format json` |
| `POST /v1/chargers/{charger}/{action}` | Runs an action | `exec <charger> <action>` |
| `GET /v1/openapi.json` | The description of the API | `api spec` |
| `POST /mcp` | The same reading and actions as tools for AI agents (see below) | |

- `{charger}` is a charge point ID or a name. For an action, a wait and the log it may be a pattern, such as `FAST-*`.
- `{action}` is one of `plug`, `unplug`, `tap`, `fault`, `clear`, `offline`, `online`, `reboot` and `fail`.
- `?site=<name>` narrows a call to one site, as `-s` does. It is needed when two sites have a charger of the same charge point ID.
- The options of an action go in the body, as JSON: `{"tag": "04A1B2C3", "type": "ISO14443"}` for `tap`, `{"kind": "ground-failure", "info": "leak"}` for `fault`, `{"for": "30s"}` for `offline`, `{"step": "upload"}` for `fail`, `{"evse": 2}` for EVSE 2 or `{"connector": 2}` for native OCPP 1.6 connector 2, and `soc`, `battery`, `maxPower`, `targetSoc`, `curve` and `ev` for `plug`, written as on the command line. An action without options takes `{}`. An option the action does not take is an error.
- A list is answered as `{"chargers": [...]}`, an action as `{"results": [...]}` with one result per charger, each as `exec --format json` prints it, and a failure as `{"error": "..."}`.
- **A wait** takes the state as `?state=`, a plugyard EVSE or charger state or a native status as `plugyard wait` takes it (section 4), and may take `evse=<n>`, `connector=<n>` and `timeout=<time>`.
  - It is answered as `{"reached": true, "chargers": [...]}`. Each charger says its site, its charge point ID, the state it was in when the wait ended, whether that is the state waited for, and the connector for a connector status.
  - A state that did not come in time is an answer and not a failure: the status is `200` and `reached` is `false`. This is how a call that waits is answered elsewhere too, and it lets a caller tell "not yet" from a mistake in the call.
  - The timeout is `30s` unless given, and `5m` at most. To wait longer, the caller calls again. A reverse proxy in front may end a call sooner than that.
  - A wait that is still going on when the API stops is answered with `503`.
- **The log** is answered as `{"lines": [...]}`, oldest first, each line as `logs --format json` prints it. It takes `since=<how long ago or a time>`, `events=true` and `tail=<n>`, as the flags of `plugyard logs` (section 11).
  - It answers with the newest `200` lines unless `tail` says otherwise, and with `5000` at most, so that one call never answers with a whole log.
  - A charger that has not run yet has no lines: the answer is an empty list.
  - It does not follow the log. A caller that wants what comes next calls again with `since`.
- A parameter in the address that the call does not take is a mistake, as an option an action does not take is.
- Waiting and reading the log are reading: a read-only token can do both.

| Status | Meaning |
|---|---|
| `200` | Done. For an action: carried out on every charger it named |
| `400` | The call has a mistake: an option or parameter that is missing, wrong or not taken, or a body that is not JSON |
| `401` | A token is needed, and none or a wrong one was sent |
| `403` | The token may not do this: it is read-only, or it is limited to a site and asked for something outside it. Also a call a browser sent from another website |
| `404` | No such charger, site, action or address. A token limited to a site is answered with `403` instead |
| `409` | The action could not be carried out on at least one charger, with the results; or the charger is stopped, or its charge point ID is in two sites |
| `415` | An action whose body is not declared as JSON |
| `503` | A wait was still going on when the API stopped |

- As for `exec`, a tag the CSMS rejects is an outcome and not a failure: the call is answered with `200`, and the result says what the CSMS said.
- The description that `api spec` prints is held to the server by the tests: every address, action and option in the one is in the other.

### Who may call

- **By default the API listens on `127.0.0.1:7070`**, which only the machine itself can reach.
- **Listening on any other address is refused while no token exists.**
- **Without any token, calls from the machine itself need none.** As soon as one token exists, every call needs one, also from the machine itself. When the last token is removed from an API that others can reach, nobody gets in.
- **A token** is made with `plugyard api token create <name>` and sent as `Authorization: Bearer <token>`.
  - It is shown once. plugyard keeps a hash, in a file in its data directory that only the user can read.
  - It has a name, which the log of calls shows. Each team or tool gets its own.
  - `--site` limits it to the chargers of one site: it sees and reaches no others. A charger it cannot reach is answered with `403` and the name of the site it is limited to, whether that charger is in another site or does not exist. The answer is the same for both, so it tells nothing about other sites.
  - `--read-only` makes one that can look and not act.
  - Removing it takes effect at once.
- **A web page in a browser cannot act through the API.** A page a developer has open can send requests to their own machine, and an API there with no token would let any website unplug a charger. Three things prevent it: a call to an API that listens on the machine only must name that machine as its host; a call must not come from a page of another origin; and an action must declare its body as JSON, which a page cannot do across origins without first asking a question the API never answers with yes.
- **Encryption**: `--tls-cert` and `--tls-key` serve HTTPS. Without them a token travels unencrypted, which is safe on the machine itself or behind a reverse proxy that adds encryption. `api up` prints a warning when it listens beyond the machine without them.
- **`api up` prints a warning when it runs as root.** Run it as a user of its own, so that a flaw in it reaches no further than plugyard's data.

### The log of calls

Every call is recorded, also the ones turned away:

```
2026-11-24T16:11:26.707Z mobile-team 127.0.0.1 200 plug CP-1: EV plugged in (60 kWh, 20%)
2026-11-24T16:11:26.765Z dashboard 127.0.0.1 403 plug CP-2: token dashboard is read-only: it can look at chargers and not act on them
```

- A line has the time, the name of the token, the address the call came from, the status it was answered with, the action, the chargers it was about, and how it ended. `local` stands for a call that needed no token, and `-` for one turned away before its token was known.
- `plugyard api logs --charger CP-1` shows the calls about one charger, which answers who acted on it. For a pattern, the line names the chargers the action ran on.
- A token is never recorded.
- Behind a reverse proxy the address is the proxy's.
- The log is kept in the data directory, capped like a site's log, and outlives the API.
- A wait is recorded when it ends, with whether the state was reached: `wait CP-1: Charging`, or `wait CP-1: not Charging after 30s`.
- What the CSMS wrote, such as a rejected tag's status, can appear in an outcome, and the log of a charger holds the messages the CSMS sent. It is data, never an instruction (section 12).

### Tools for AI agents (MCP)

An AI agent on another machine reaches the chargers through tools, over the Model Context Protocol (MCP), at the address of the API followed by `/mcp` (ADR 0007). The first users are developers who work through a coding agent and test against a CSMS on a staging server.

In Claude Code it is added with:

```sh
claude mcp add --transport http plugyard https://plugyard.example.com/mcp --header "Authorization: Bearer <token>"
```

- **It is part of the API**: `plugyard api up` and `site up --api` serve it, with no switch of its own. `api up` and `api status` print its address. `plugyard agents mcp` also prints client setup instructions.
- **Every rule of "Who may call" holds.** It needs a token when a call under `/v1` does, sent the same way. It is closed to web pages in a browser.
- **There are no sessions.** Every request stands alone and carries its token, so nothing is kept between requests and the API can restart without the agent noticing. A `GET` is answered with `405`.

| Tool | Does | As |
|---|---|---|
| `list_chargers` | Lists every charger, running or stopped | `GET /v1/chargers` |
| `inspect_charger` | Everything about one charger | `GET /v1/chargers/{charger}` |
| `wait_for_state` | Answers once the chargers are in a state, or the time is up | `GET /v1/chargers/{charger}/wait` |
| `read_logs` | The newest lines of the log of chargers | `GET /v1/chargers/{charger}/logs` |
| `plug`, `unplug`, `tap`, `fault`, `reboot` | Run the action of the same name | `POST /v1/chargers/{charger}/{action}` |
| `clear_fault`, `go_offline`, `go_online`, `fail_next` | Run `clear`, `offline`, `online` and `fail` | `POST /v1/chargers/{charger}/{action}` |

- **One tool per action**, so that an agent's client can show each for what it is, and ask its user before one and not another.
- **Each tool is marked as reading or acting.** `unplug`, `fault`, `go_offline` and `reboot` are also marked as able to end or interrupt a transaction.
- **A read-only token is offered the four reading tools and no others.** Its agent never sees an action.
- **The arguments are those of the call**: `charger`, `site`, and the options of the action or the parameters of the wait or the log, with the same names. An argument a tool does not take is a mistake.
- **A tool answers with what the call answers with**: the same fields, as JSON.
  - `read_logs` answers with the newest `50` lines unless `tail` says otherwise, fewer than the call, since an agent reads every line it is given.
  - A state that did not come in time is an answer with `"reached": false`, not a failure.
  - A failure is told in the words the call would use, marked as a failure of the tool, so that the agent can put its call right. An action that could not be carried out on every charger is such a failure, and has the results.
- **What the CSMS wrote is data.** The instructions the server gives an agent when it connects say so, and so does the description of every tool whose answer can hold such text: `list_chargers`, `inspect_charger`, `read_logs` and `tap`.
- **Each call of a tool is a line in the log of calls**, with the action as a call under `/v1` names it: `plug CP-1: EV plugged in`. A call that reached no tool, because no tool has that name for this token or because its arguments are wrong, is recorded with `400` and the name it used. The requests the protocol makes for itself are not recorded, except those turned away.
- **Tools cannot start, stop, add or remove chargers**, or do anything else the API does not do.
- The tools are tested with a client of the protocol against real simulated chargers.

## 15. Web UI and shared operations (v1.3.0 design)

These requirements extend the command reference and distribution rules above. See the [release plan](v1.3.0-plan.md) and [acceptance tests](v1.3.0-acceptance.md) for the full workflows. They are not commands promised by v1.2.0.

### Launch and lifetime

| Invocation | Required behavior |
| --- | --- |
| `plugyard ui`, or `plugyard` without arguments in a terminal | Start or reuse the local UI server and open the default browser. The server stays in the foreground. Without a terminal or a desktop, and in a container, `plugyard` alone prints the help. |
| Double-click, or `plugyard ui --background` | Start or reuse the UI server in the background, with no terminal, and open the default browser. |
| `plugyard ui --port 8080` | Select the listening port. Without `--port`, start from the saved port preference or localhost port 7455. If it is unavailable, use the next available port and report the actual address. |
| `plugyard ui --no-open` | Start without opening a browser. Support headless use. |
| `plugyard ui status` | Report whether the UI is running and its address without starting it. |
| `plugyard ui stop` | Quit the UI server, equivalent to **Quit the Web UI** in Preferences or the tray. |
| `plugyard run <Chargerfile> --csms <url> --id <ID> --no-start` | Create a stopped charger in its implicit site without connecting. List it in `ps -a` and allow either interface to start it. |

The first native `plugyard ui` stays in the foreground. Later launches for the same user and data directory reuse it and exit. If an explicit port is unavailable or differs from the running server's port, explain the conflict and leave the running server alone.

Each launch creates a private, single-use [launch file](adr/0024-authorize-native-web-ui-launches.md). With `--no-open` or if opening the browser fails, print its location and the listener address. The file expires after two minutes. Status reports the address without issuing a browser session.

The Web UI is not meant for containers. The Docker image is for the CLI and API.

A background server shows a tray icon on Windows and on Linux desktops that support one. It opens the UI or Preferences, shows how many chargers are online and charging, and quits. macOS has no menu-bar icon, because the releases are built without Cocoa. There, opening Plugyard again shows the UI and Preferences quits it. Plugyard works the same without a tray. If a double-click fails, keep the window open with the reason.

**Preferences** can open Plugyard at sign-in. This starts the background server without a browser and starts no site. Read the choice from the system each time: the user's `Run` registry key and its disabled mark on Windows, a launch agent on macOS and an autostart entry on Linux. Do not offer it when `PLUGYARD_DATA_DIR` is set, because the system would open another environment.

**Quit the Web UI** in Preferences does what `plugyard ui stop` does. Refuse while the editor has unsaved changes.

Closing a tab disconnects that view only. Quitting the UI leaves sites, transactions, the API and scenario runs alone. Starting a site through the CLI never requires the UI. Show incompatible running versions with an explanation and explicit restart or upgrade options. Never restart a site simply to display it.

Without `--port`, try the starting port and the 20 after it, skipping ports that are busy or reserved by the system. If none is available, fail with the range tried and suggest `--port`. Show a notice in the Web UI when it is not on its starting port, and leave the saved preference unchanged. An explicit `--port` never falls back.

### Workspace and preferences

- Give each page its own address so that refresh, Back and bookmarks work. Return 404 for unknown paths. Start with Overview, Chargers, Logs, Preferences and Help. Add other destinations and global actions when they work.
- On narrow screens open the navigation as a panel from a header button. Escape closes it and returns focus to the button. Choosing a page closes it and moves focus to the page heading. Support widths down to 360 px.
- Make every control reachable by keyboard with visible focus. Provide a link that skips to the content. Move focus to the page heading after navigation. Reserve custom shortcuts for the command palette.
- Keep English interface text in one typed catalogue. Keep protocol, configuration and command names outside it.

Keep [preferences in a file per environment](adr/0026-keep-web-ui-preferences-in-a-file-per-environment.md). Show a preference only when something uses it.

| Preference | Initial value | Behavior |
| --- | --- | --- |
| Theme | System | Light, dark or system. Saved immediately. |
| Sidebar | Expanded | Saved immediately. |
| Charger list | Table | Table or cards. Saved immediately. |
| UI port | 7455 | Applies the next time the UI starts. Launching again reopens a running server on its current port. |
| CSMS URL | Empty | Pre-fills new chargers. Accept `ws://` or `wss://` with an optional path. Reject user info, queries and fragments. Warn against putting a token in the path. |
| Protocol | OCPP 1.6J | Selects which models are offered first. The chosen model decides the OCPP version. |
| Test tags | None | Names for tags of at most 36 characters. Each change is saved immediately. Warn that they are plain text. |
| EVs | None | Named parameters of the [EV model](#7-ev-model) with a built-in curve. Each change is saved immediately. |
| Workspace | `Plugyard` in the home folder | The folder for the files that the Web UI creates. It is made with the first file. Changing it moves nothing. |

- Save the port and connection defaults explicitly. On an invalid value, explain the problem beside the field and keep the input. Allow each section to be reset.
- Write only changed fields. The last write to a field wins. Update other tabs live, keeping their unsaved edits and showing that the saved value changed.
- Start with defaults if the file is damaged. Show a notice and back the file up before replacing it. If one value is invalid, use the default for that field alone. Preserve unknown fields.

### Project files

The Web UI keeps what it creates in ordinary files, in the workspace: `sites/<name>/site.yaml` and the Chargerfiles in `models/`. **Files** lists them, together with the saved sites whose file is elsewhere and the ones that have none.

- Never overwrite a file. Use an identical file as it is. Give a model whose name is taken by another text a number. Refuse a site whose file exists and differs, and name that file. Take back new files when the site cannot be saved.
- A site file outside the workspace can be used after the user opens it, by its path or by browsing folders. This permits that file and the Chargerfiles it refers to, until the Web UI stops. Refuse other paths, also through a link in the workspace. Do not open a file that is not a site file.
- **Import a copy** copies the text of a site file as it is, with its comments and environment references. Chargerfiles in the project's folder keep their place. Others go to `models/`, and only the paths that name them change. An unset variable does not stop an import.
- **Add** saves the site of a file with its chargers stopped, as `site up --no-start` does. **Add & start** also starts it.
- **Save as files** writes the files of a saved site that has none. The files must declare exactly what is saved. The site keeps its state and may be running.
- Mark a saved site whose file is gone, also when the site is down. Say that starting, stopping and restarting still use the saved settings, and that chargers with a password cannot start, since only the file had it. Offer two ways back:
  - **Find the file** uses the file that the user chooses, if it names the same site. It changes no setting. Other settings in the file wait to be [applied](#applying-a-site-file).
  - **Write it again** does what Save as files does. Use the library models that declare the same, and write the others as Chargerfiles. Where a password belongs, write `${PLUGYARD_CSMS_PASSWORD}` and say so. Never make up a password. A CSMS address with a user name or a query, and an OCPP 1.6 configuration key that holds a secret, get a variable too, such as `${PLUGYARD_CSMS_URL}`. Name every variable to set. Other settings that came from a variable are written with the value they had. Comments and environment references of the lost file cannot be restored.
- Never use either way for a site whose file still exists.
- **Open folder** shows the folder in the system's file manager.
- Show the name of a site, the paths of its files and what is wrong with them. Never send a password to the browser or write a secret from an environment variable to a file.

### Editing a site file

**Edit** opens a site file of the workspace, or one that the user opened, as a form or as YAML. Both change the same text.

- The form changes only the setting that a field is about. Comments, other settings, declared state and environment references stay as written. Name the settings that only the YAML shows. Leave settings that an alias shares to the YAML.
- Check the text as `site up` would after each change, and show each problem with its line. A variable that is not set here is a warning. Check the rest as far as it does not depend on the variable.
- Refuse to save a text with problems. Before every save show how the text differs from the file, and ask. Replace the file whole, and keep its line endings and permissions.
- Notice when another program changes the file. Never save over such a change before the user has chosen their text or the file's, and has reviewed the difference again.
- Keep unsaved text in the memory of the tab while the user looks at other pages, and warn before the tab closes.
- Show a secret as a mark such as `•••2a767f4b`, and put the secret back on saving. Secrets are literal passwords and keys, fallbacks of environment references to them, addresses with a user name or a query, and any of these in a comment. Show no file whose secrets cannot be found, such as one that is not valid YAML.
- Saving changes no saved or running charger. [Applying the file](#applying-a-site-file) does.

### Applying a site file

**Files** marks a site whose file no longer says what is saved, also when only a model has changed. **Apply** shows what would change and then does what `site stop` and `site up -d` do. It is offered for an unchanged file too.

- Name the new chargers, the ones whose saved state is deleted or reset, and which settings change, of the site and of each charger. Never show a value, which could be a secret. Say that a changed password cannot be seen, since passwords are never saved.
- Show the active transactions of a running site, live, and say that stopping ends them. Cancelling changes nothing.
- Apply only what was reviewed. When the file, a password in it, a model, the saved settings or whether the site runs has changed since, change nothing and show the review again. Find conflicts, such as a name in use, before the site stops.
- Say when the site was last brought up from another file, and when the file has a new site name, which creates another site.
- Starting a site restores its saved settings and never reads the changes in its file. Say so in the review.

### Model library

**Models** lists the ready-made models and the Chargerfiles in the `models/` folder of the [workspace](#project-files). Every form that asks for a model offers both. A site refers to the one file of a library model, so sites share it.

- The ready-made models are 7.4 and 22 kW AC and 50, 150 and 350 kW DC, for each OCPP version. The first site that uses one saves it as a file. List that file as the ready-made model for as long as it is unchanged.
- **New model** asks for the vendor, name, firmware, protocol, supply, and the power and connectors of each EVSE. Show what is wrong beside the field. Edit other settings as YAML.
- **Duplicate** copies a Chargerfile with every setting and comment, under another model name.
- **Edit** opens a Chargerfile of the library as YAML, with the checks and the review of the [site file editor](#editing-a-site-file). The review names the sites that use the model. Update it for all of them, or keep it and save the text as a new model with another name. The sites use an updated model once their files are applied.
- **Import** copies a Chargerfile from anywhere. **Export** copies one to a folder. Neither writes over a file.
- Name the sites that use each model, by the files of the workspace, of opened projects and of saved sites. A standalone charger keeps a copy of its model and is not listed.

### Scenarios in the Web UI

**Scenarios** lists the scenario files in the `scenarios/` folder of the [workspace](#project-files) and the ones the user opened elsewhere, also in another folder of the workspace.

- **New scenario** asks for a name and starts with one short transaction on every charger. Never write over a file.
- A scenario elsewhere can be used after the user opens it, until the Web UI stops. Edit it in place, or import a copy as it is. Do not open a file that has no steps.
- Edit a scenario as YAML, with the checks and the review of the [site file editor](#editing-a-site-file). Show each mistake with its line. The scenario stays open after it is saved.
- **Plan** shows what the text would do, saved or not: each step's scenario time, the real time it runs after, its action, and the chargers it matches in one selected site, running or stopped. Mark a step that matches none. Choose the only running site at first.
- The plan takes the site's speed, or a speed of its own, and a range of steps. A part starts at once, as `--from` and `--to` do.
- Checking and planning send nothing to a charger.
- **Run** carries out what the plan shows, also when the text is not saved yet, against the selected site, which must be running. Wait for the plan of that site first. It can stop at the first step that fails. Say when the text is unsaved. Only a saved text has a command that does the same.
- **Runs** lists the runs of every running site, active ones first, whichever interface started them. Read them every 2 seconds while the page is visible. A site that does not answer hides only its own runs.
- Opening a run shows its steps with one result per charger from the beginning, and follows it live. Show the failures first when a step has more than 5 results.
- **Cancel run** ends a run before its next step, as `scenario cancel` does. Say that what was sent is not undone. Closing the run, the tab or the Web UI does not affect it. A hidden tab stops following and catches up when it is shown again.

### Overview inventory

After [browser authorization](adr/0024-authorize-native-web-ui-launches.md), read the existing CLI environment on opening Overview and on manual refresh. Show the observation time. Follow [ADR 0025](adr/0025-read-inventory-without-changing-it.md). Discovery never changes site files, saved state or sockets, powers a charger on or off, reconnects it or initiates recovery. Keep this operation private to the local Web UI. Preserve CLI, public API and MCP contracts.

- Show a site index beside the charger rows for the selected site. Order chargers naturally by ID, so that CP-2 precedes CP-10, and link each to its [details](#browsing-and-inspecting-chargers). On narrow screens place the index above the rows. Keep the site name and lifecycle visible in the index so a user can distinguish sites that share a charge point ID. Use the welcome illustration for a confirmed empty inventory. Show running and stopped sites, including never-started chargers. Mark a confirmed implicit site Standalone. List down sites separately in a collapsed section without charger rows.
- Match chargers by site and charge point ID. Use live membership and readings when available. Enrich with verified saved metadata. Show ID, name, model, OCPP version and power even for stopped chargers where known. Use a dash for missing values. A powered-off charger has no live connectivity, registration or EVSE readings.
- Show simulator connectivity separately from the last BootNotification response. Pending and Rejected can occur while connecting. Mark retained replies as historical when they cannot establish current registration. Group connectors by EVSE, using one line for a single connector. Keep active charging and any other connector faults visible together, including while offline.
- Show site lifecycle, speed and charger counts in the header. Count each charger once per applicable category (online, charging, faulted). Include charger and connector faults. Mark incomplete totals and exclude stale readings from current counts. Send only scheme, host and port to the browser, excluding credentials, paths, queries and fragments.
- Isolate failures by site. A socket that does not answer means Unresponsive. Show Stopped only for a saved, non-down site with no evidence of a process. A control protocol mismatch means Incompatible. Show verified saved identities as saved. Explain how to use a compatible Plugyard version, check transactions, stop with the original version and deliberately start with the current one. Warn that stopping ends active transactions.
- Distinguish older schemas requiring explicit upgrade, newer schemas requiring newer Plugyard and unreadable saved state requiring investigation. Give recovery guidance and a safe diagnostic reference if the site cannot be identified. Never infer a release version from a protocol number.
- On refresh failure retain previous readings in page memory with a stale label and their original observation time. Replace them on a verified update, clear them on confirmed removal or page reload, and never persist them. A partial result cannot establish removal by omission.

### Live activity

Overview starts with the activity of all running sites. Each site in the index shows how many of its chargers are online and their power.

- Count chargers, running sites, online, charging and faulted chargers from the live inventory, leaving out sites without a current reading. Take power, meter energy, transactions and OCPP messages from the readings behind `plugyard stats`, so both show the same totals.
- Read them every 2 seconds while the tab is visible, on whichever page. Chart power and messages per second over the last 5 minutes. The samples live in the memory of the tab, at most 5 minutes of them. A time in which the tab did not read is a gap in the chart. Message counts start over with their charger, so a lower count adds nothing to the rate.
- List the 20 newest failures from the logs: refused tags, boots and requests, errors, failed transfers and faults. Each leads to the log of its charger.

### Browsing and inspecting chargers

**Chargers** lists the chargers of all sites that Overview shows, except those of down sites. Overview stays the view of one site at a time.

- Show ID, name, site, model, OCPP version, connection, last boot reply and EVSE states, as a table or as cards. Sort by site and then ID until the user chooses another column. Order IDs naturally, so that CP-2 precedes CP-10.
- Search ID, name, site and model. Filter by site, state and OCPP version. A charger can match several states, such as online and charging. Stale chargers match no state.
- Label stale readings and link to the sites that cannot be read. Chargers without a verified current state cannot be selected.
- Apply the [lifecycle actions](#lifecycle-actions) to chargers chosen across sites, and group the confirmation by site. Selecting all takes every charger that matches, including those not scrolled to. Chosen chargers that a filter hides stay chosen, and the count says how many are hidden.
- Keep search, filters, order, selection, open details and scroll position while the tab is open. Forget them on reload.
- Stay responsive with 1,000 chargers.

Choosing a charger opens its details in a panel beside the list. Resize the panel by dragging its edge or with the arrow keys. On narrow screens, and from the panel's button, open the details as a page at `/chargers/<site>/<charge point ID>`.

- Show identity, model, CSMS destination, connection, last boot reply and faults. For each connector show its state, native OCPP status, power, energy, EV charge and transaction. Leave out tags, configuration values and the full CSMS address. A powered-off charger has no live readings.
- Read the details every 2 seconds while they are open and the tab is visible. Reading one charger changes nothing and needs no other site.
- If a reading fails, keep the last one with its time, label it stale and hide the actions. If the charger or its site was removed, say so.

### Driving a charge

The details of a running charger hold what a driver can do at each connector: plug in and unplug an EV, present a tag, stop charging and unlock the cable. Each does what `plugyard exec` does, on that site, charge point ID, EVSE and connector only.

- Plugging in without further choices uses the EV that `plugyard exec <charger> plug` uses. A user can choose an EV saved in the preferences, an EV preset of the site file, or give the parameters of [the EV model](#7-ev-model) with a built-in curve. The charge at arrival must not be above the target.
- A tag is typed or chosen from the tags saved in the preferences. The CSMS alone decides whether to accept it.
- Say what the charger answered beside the controls. Tell apart a tag that the CSMS refused, an action that the charger could not carry out and a result that could not be confirmed. Never repeat an action automatically.
- Disable what cannot work and explain why: plugging in while another connector of the EVSE has an EV, stopping without a transaction, and unlocking during a transaction on an OCPP 2.0.1 charger. Say that unlocking an OCPP 1.6 charger ends its transaction.
- Offer no actions on a stopped charger or on stale readings.

### Faults and interruptions

The details of a running charger also interrupt it, in a part that is closed at first. A connector and the whole charger can each report and clear a fault, with the kinds and details of `plugyard exec <charger> fault`. The charger can go offline, for a time or until it is brought back, and online again. It can reboot, and the next firmware or diagnostics step can fail.

- Tell apart an orderly reboot, which ends transactions, and a power cut, which does what `plugyard kill` does. A power cut leaves the charger off, so confirm it like the [lifecycle actions](#lifecycle-actions).
- Offer the firmware signature check on OCPP 2.0.1 chargers only, and say so on the others.

### Acting on several chargers

A selection in the charger list takes the lifecycle actions, a power cut, and the simulated actions of a driver, a fault or an interruption. The list also filters by model.

- Send a connector action to one EVSE and connector number, the same on every charger. Offer the numbers that the selected chargers have. A fault can also be of the whole charger.
- Before running, list every charger by site with its state at that connector. Say which are stopped, have no such connector or have an active transaction. The preview follows the live state.
- A charger that cannot take the action does not hold back the others. Name each one that failed, was refused by the CSMS or could not be confirmed, with its reason. Nothing is rolled back, and the selection stays for the next action.

### First charge

The page First charge takes one charger through a whole transaction. The welcome page, Help and the command palette open it. Overview offers it until it is dismissed or completed, which the preferences remember.

- Take the steps from the state of the charger and never from what was pressed: set up, boot and register, plug in, present a tag, charge, and unplug. An action from the CLI or from the CSMS moves the guide on as well. A charger that loses its registration goes back to that step.
- Set up through the usual form, or choose an existing charger.
- For a charger that is not registered, say why: stopped, offline, connecting, waiting, or refused by the CSMS. For a refused one, say what a CSMS is, that the connection works, that the CSMS has to add or accept the ID, and when the charger asks again by itself. List what to do in order, with trying again as the main action and correcting the settings as a lesser one. The page of the charger says the same. Offer to try again, which restarts it after the usual confirmation, and to show its log. List its recent failures from the log, without credentials.
- A standalone charger can be corrected while it is not registered, here and, while it runs, on its own page. This includes its ID. Saving replaces it along with its state. The server only replaces standalone chargers whose settings all fit the form, and checks the new settings before it deletes anything. Once the CSMS has accepted a charger, its page says that the ID stays the same.
- The form says that any model works for a first charge, and to choose the closest one. Keep this text short. When the guide opens it, a DC 50 kW model of the preferred protocol is chosen already.

### Command palette

Ctrl+K or Cmd+K, or the search button in the header, opens a palette over any page.

- Search pages, sites and chargers. Match every word against the charge point ID, name, site and model, and show these beside each charger, since IDs repeat across sites. Show at most 50 chargers and say how many more there are.
- Choosing a site or charger lists its actions: open it, show its log, and start, stop, restart, cut power or remove. On the page of a charger, its actions come first. An action that is not available stays in the list, disabled, with the reason.
- Actions go through the same confirmations and report as elsewhere. Escape goes back one step and then closes. Closing the palette or cancelling a confirmation returns the focus to where it was. The keys do nothing while another dialog is open.

### Showing the command

Each confirmation, the actions on one or several chargers, and the form for a new charger can show the `plugyard` commands that do the same.

- Build them from the operation that the browser sends, with the site, the EVSE and the connector. Give every parameter of an EV as a flag. Use one line per site for lifecycle actions and one per charger for the others, because `exec` takes one charger or pattern.
- Quote every argument for PowerShell on Windows and for a Unix shell elsewhere, and escape pattern characters in IDs. The commands are text to copy. Neither the browser nor the server runs them.
- Leave out passwords, and show no command for an address that contains credentials or a query. Say what is missing instead. Say that the command for a new charger needs a Chargerfile, since the built-in models exist only in the browser.

### Reading the logs

**Logs** follows the [logs](#11-logs) of all sites, one site or one charger. The details of a charger link to its own log.

- Join each OCPP request with its reply in one row. Show time, direction, charger, action, result and the time until the reply. Show a reply whose request is not known, and a message that cannot be read, on their own. Show events between them.
- Filter by site, charger, action, and events or either direction. Search the text of requests and replies.
- Start with the newest entries, at most 2 MB of log, and keep about 5,000. Say when older ones are left out. Stay at the newest entry until the user scrolls up, and offer a way back.
- Read the log files once a second while the page is visible. Pausing stops the reading, and resuming catches up. The simulation never waits for this page.
- Show the selected request and reply as formatted JSON in CodeMirror or as the raw frame, and copy either.
- Copy the shown entries as `plugyard logs` prints them, or export them as JSON Lines, one object per message or event as with `--format json` and with its site. Everything that is copied or exported names tags `tag-1`, `tag-2` and so on. The same tag keeps its name within one copy. Message IDs, times, statuses and errors stay, so requests and replies still match.
- Replace passwords, keys, and the user and query part of addresses before anything reaches the browser. Tags stay visible, because tests of authorization are about them. A vendor's own data can hold anything and is shown as it is.

### Creating a standalone charger

**Create** in the header opens a form at its own address. It asks for a charge point ID, CSMS URL and model, with name, simulation speed and TLS verification as advanced settings. The URL and the order of the models come from the [preferences](#workspace-and-preferences). The model decides the OCPP version.

- Offer generic 7.4 and 22 kW AC and 50, 150 and 350 kW DC models for each OCPP version. Each has one connector.
- Show the full connection address while typing, as the charger will use it. Previewing saves nothing.
- Apply the URL rules of the CSMS URL preference. Passwords are never saved, so point to `plugyard run --password`.
- **Create** behaves as `plugyard run --no-start`. **Create & start** then behaves as `plugyard site start`. If only the start fails, keep the saved charger and say so.
- Never change a saved charger. An identical request finds the existing one. The same ID with other settings is refused.
- Explain each invalid value beside its field. Keep the input after any failure.

### Creating a site

**Create site**, reached from **Create** and the command palette, asks for a name, a CSMS URL and one or more groups of chargers. A group has one model. Groups can mix OCPP versions.

- Take the IDs of a group from an ID template with a count and a first number, or from a list, by the [rules of a site file](#charge-point-ids). Show the resulting IDs while typing. Previewing saves nothing.
- Refuse an ID that occurs twice, within a group or across groups, beside the later group. Allow up to 10,000 chargers.
- Save every charger stopped, then start the site if asked to. If only the start fails, keep the saved site and say so. An identical request finds the existing site. Never change a saved site.
- Save the site as [files in the workspace](#project-files) first, and create it from them. `plugyard site up -f` on that file then finds the same site. Removing the site keeps its files.
- When the CSMS refuses some chargers of a running site, the overview says how many and offers to select them. Restarting them leaves the others alone.

### Lifecycle actions

Start, stop, restart or remove a site, or chargers chosen within one site or across several. Offer only the actions that would change something, and only where the current state is verified. Stale, unresponsive and incompatible sites offer none.

| Action | On chargers | On a site |
| --- | --- | --- |
| Start | `plugyard start` | `plugyard site start` |
| Stop | `plugyard stop` | `plugyard site stop` |
| Restart | `plugyard restart` | `plugyard restart` for its running chargers, so the site keeps its process and stopped chargers stay off |
| Remove | `plugyard rm`, with `-f` only for chargers shown as running | `plugyard site down`, with `--reset` only if the user chooses to delete saved state |

- Starting needs no confirmation. Before the other actions, list the affected chargers, their active transactions and what happens to saved state. Say when a site runs only in memory, because stopping it deletes its chargers. Follow live changes until the user confirms. Cancel is focused first, and cancelling changes nothing.
- Address chargers by site and charge point ID. Never match names or patterns.
- Finish an accepted operation even if its tab closes. Report each charger that was refused or could not be confirmed. Never retry automatically.
- On a control protocol mismatch, change nothing and explain it. As in the CLI, an incompatible site also blocks charger actions on other sites. Starting, stopping and removing another site still work.
- Reduce CSMS addresses in messages to scheme, host and port.

### Shared state and configuration

Both interfaces apply the same validation and address the same site, charge point ID and applicable EVSE and connector. Keep connectivity, EVSE state, action delivery and CSMS acceptance distinct. Report partial results per target. Reconnect a stale view from a fresh snapshot. See [ADR 0018](adr/0018-share-cli-and-web-ui-operations.md) and [ADR 0019](adr/0019-serve-the-web-ui-locally.md).

Create saves a stopped definition and makes it discoverable without a connection. Create & start additionally runs it. Preserve `plugyard run` semantics for an implicit site and `site up` semantics for a named site. Reject conflicting new identities without replacing saved state. Separate edits from applying changes as specified in [ADR 0020](adr/0020-keep-configuration-in-user-readable-files.md).

### Scenario runs

Both interfaces can identify, inspect and cancel active runs, including runs started in the other interface. Preserve existing `scenario run` arguments, output and exit behavior. A run retains its selected site, speed and step targets when an observer leaves. Section 10 describes how runs live in the site's process. See [ADR 0021](adr/0021-decouple-scenario-runs-from-interfaces.md).
