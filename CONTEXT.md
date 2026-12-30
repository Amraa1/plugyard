# plugyard

An OCPP charger simulator for testing a CSMS without physical hardware. The CLI and Web UI control the same chargers and sites.

## Language

**Charger**:
One simulated instance, with its own charge point ID and its own connection to the CSMS. It exists whether powered on or stopped. It is what OCPP 1.6 calls a Charge Point and OCPP 2.0.1 a Charging Station.
_Avoid_: Charge point, charging station, container, instance

**Model**:
A kind of charger: its vendor, model name, firmware version, connectors, maximum power and default configuration. Many chargers can be instantiated from one model.
_Avoid_: Image, template, profile, type

**Chargerfile**:
The file that declares one model.
_Avoid_: Model file, definition file

**Model library**:
The collection of charger models a user can choose from and reuse across sites.

**Workspace**:
The user's chosen home for site definitions, charger models and scenarios created through the Web UI. A site can also belong to an external project.

**Site**:
A named group of chargers with a shared lifecycle. Every charger belongs to exactly one site.
_Avoid_: Project, stack, fleet, group

**Inventory**:
The **Sites** and **Chargers** known to Plugyard in one environment. A **Down site** remains visible as a site while its chargers are out of the inventory.

**Stale reading**:
The last observation of a **Charger** or **EVSE** that Plugyard can no longer confirm. It describes the moment it was observed.

**Implicit site**:
The one-charger site created from a Chargerfile without a site file. Its name is the charger's charge point ID.

**Stopped site**:
A saved site with no running process. Its chargers are visible and can be started individually or together, even before their first boot.

**Down site**:
A site taken out of the charger inventory. Its saved state can be reused when the site is brought back.

**Declared stopped**:
A charger startup setting that leaves the charger off when its site starts. The charger can still be powered on individually.

**EVSE**:
A numbered part of a charger with one or more connectors. It delivers energy to one EV at a time.
_Avoid_: Outlet, port, charging point, side

**Connector**:
An outlet of an EVSE that one EV can plug into. Only one connector of an EVSE is in use at a time.
_Avoid_: Plug, socket, port, EVSE (an EVSE can have several connectors)

**EV**:
The simulated vehicle drawing energy from a connector. It exists only while plugged in and has no identity of its own.
_Avoid_: Car, vehicle, battery

**EV preset**:
A named set of EV parameters that a plug-in can refer to.
_Avoid_: EV profile, EV model, vehicle type

**Scenario**:
A sequence of timed actions on chargers.
_Avoid_: Script, test, playbook

**Scenario template**:
A reusable recipe that produces a scenario for the selected chargers and supplied parameters.

**Scenario run**:
One execution of a scenario against selected chargers in a single site. The same run can be observed and cancelled from either interface.

**Speed**:
How many times faster than real time the EVs of a site charge. A scenario run inherits the site's speed unless given a speed of its own.
_Avoid_: Time scale, multiplier, acceleration, rate

**Scenario time**:
Time as a scenario writes it, counted from the start of the run. It passes faster than real time by the speed of the run.
_Avoid_: Simulated time, virtual time, step time

**Charge point ID**:
The identifier by which the CSMS knows a charger. Plugyard requires it to be unique within a site.
_Avoid_: Charger ID, station ID, serial

**Name**:
A second handle for a charger, used on the command line in place of its charge point ID and unique on the machine. The CSMS never sees it.
_Avoid_: Alias, label, nickname

**Saved state**:
What a charger remembers while it is powered off, so that it comes back as the same charger.
_Avoid_: Snapshot, persistence, volume

**State**:
Plugyard's one-word summary of a charger or an EVSE, such as `charging` or `finished`. It reads the same whichever OCPP version the charger speaks. The OCPP version's own word for the same moment is its status.
_Avoid_: Status (the word OCPP uses for its own), phase, condition

**Declared state**:
The state a site file says a charger is in each time it powers on, such as offline, faulted or with an EV plugged in. Where it speaks, it takes the place of the saved state.
_Avoid_: Starting state, initial state (it holds at every power-on, not only the first), desired state (nothing enforces it between power-ons)

**Renewal**:
The replacing of a declared EV that is done by a fresh one: the full EV leaves its connector, and after a while another of the same EV preset arrives.
_Avoid_: Respawn, turnover, swap, replacement, refresh

**CSMS**:
The backend system under test that chargers connect to and exchange OCPP messages with.
_Avoid_: Central system, backend, server

**Transaction**:
One period on an EVSE whose start and end the charger reports to the CSMS. The charger may report these events after a disconnect, and the period can begin before a tag is presented or end after energy stops flowing.
_Avoid_: Session, charging session, charge

**Tag**:
The identifier a driver presents to a charger to start or stop a transaction, with a type such as ISO14443 or eMAID. OCPP 1.6 carries it in the `idTag` field and has no type; OCPP 2.0.1 carries it in `idToken`.
_Avoid_: Card, RFID, token, badge

**Action**:
Something done to a running charger from outside, such as plugging in an EV, presenting a tag or raising a fault.
_Avoid_: Command, operation, event

**Fault**:
Something wrong with a connector, an EVSE or the charger as a whole, such as a ground failure or a high temperature, reported to the CSMS until it is cleared. Some faults stop charging and some do not. Each OCPP version reports a fault in its own way: 1.6 with an error code, 2.0.1 with an event.
_Avoid_: Error (an error is an answer to a message), failure, alarm

**Diagnostics log**:
The charger's own record of events and OCPP messages, which the CSMS can request for a range of time.

**Setting**:
A value of a charger that changes how plugyard simulates it, such as the heartbeat interval or which meter values are sent, known by one name whichever OCPP version the charger speaks. A value the CSMS can read and write but plugyard does not act on is not a setting: it is kept under its OCPP name.
_Avoid_: Config key, configuration key, variable (the names OCPP 1.6 and 2.0.1 use), parameter

**Device Model**:
The OCPP 2.0.1 view of a charger as components and variables, including its EVSEs, connectors, settings and passthrough variables.

**Passthrough variable**:
A native Device Model value that the CSMS can read and write and that has no effect on the simulation.

**Charging profile**:
A limit over time that the CSMS puts on charging, for one transaction, for every transaction, or for the charger as a whole.
_Avoid_: Schedule (a schedule is the part of a profile that holds the limits), power limit, throttle

**Charging schedule**:
The timed periods of a charging profile. Each period gives the maximum power or current the EV may draw until the next period or the end of the schedule.

**Composite schedule**:
The forecast of how much power or current an EVSE or an entire charger can draw over a requested period, given its charging profiles and limits.

**Charge curve**:
The share of its maximum power that an EV accepts at each state of charge.
_Avoid_: Power curve, charging profile (an OCPP term for a limit the CSMS sets)

**ID template**:
The text in a site file from which the charge point IDs of an entry's chargers are made, such as `FAST-{n:03}`.
_Avoid_: ID pattern (a pattern selects chargers in a command), naming scheme

**Web UI**:
Plugyard's local browser interface for managing the same sites, chargers and scenario runs as the CLI. Opening Plugyard from the Start menu or the applications opens it.
_Avoid_: Desktop app (Plugyard has no window of its own), browser interface, dashboard

**Preference**:
A user's choice about how the Web UI looks, launches or pre-fills forms in one **Plugyard environment**. It never changes an existing charger or a default of the other CLI commands.
_Avoid_: Setting (a value that changes how a charger is simulated), option, configuration

**Browser session**:
Permission for a browser tab to manage a Plugyard environment through the Web UI. Multiple tabs can have separate browser sessions while sharing the same running sites.

**Plugyard environment**:
The sites, chargers and saved state that one operating system user manages in a single Plugyard data directory.

**API**:
The HTTP interface through which a caller with no shell on the machine acts on chargers and reads them. It offers the actions and nothing more.
_Avoid_: REST API (it is not a full one), control API, remote control (a remote start or stop is something the CSMS does)

**API token**:
The secret a caller of the API sends to show it may call, known by a name that the log of calls shows.
_Avoid_: Token alone where a tag could be meant, key, password, credential

**Tool**:
One reading or one action of the API as an AI agent calls it, over the Model Context Protocol (MCP). A tool either reads chargers or acts on them.
_Avoid_: Function, command (a command is typed on the command line), endpoint

