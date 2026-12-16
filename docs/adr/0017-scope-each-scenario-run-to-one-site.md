# Scope each scenario run to one site

A scenario run targets one site and inherits its speed by default. A run can select one charger, a subset, or all chargers in that site, including a single charger in an implicit site. Running the same scenario against several sites uses one command per site. This preserves each site's timing and gives each run an explicit target boundary. A shared run across sites would need rules for combining different site speeds and resolving charger identities across sites.

Scenario time within each run follows [ADR 0008](0008-scenario-time-follows-the-speed-of-the-run.md).
