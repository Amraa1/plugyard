# Simulate ISO 15118 behavior for CSMS tests

Plugyard lets CSMS developers define realistic chargers and run 2,000 of them on a developer laptop. Plugyard owns the EV simulation, charging profiles, transactions, and OCPP connections so a fleet can run in one lightweight site process. [Scale requirement and measurements](../SPEC.md#9-running-and-saved-state)

A follow-up to [issue #50](https://github.com/Amraa1/plugyard/issues/50) can use Plugyard's simulated EV to exercise the CSMS-facing OCPP 2.0.1 flows for ISO 15118-2 charging needs, schedule negotiation, and Plug & Charge. The simulated EV supplies its needs and schedule choices to the charger. The charger applies the same profiles and reports the same simulated energy and transaction behavior as the rest of the site.

EVerest is an optional reference that runs separately against the same CSMS in a small software-in-the-loop setup. A reference run can show how a complete ISO 15118 exchange reaches the CSMS. Plugyard can use those observations to check its scenarios while keeping the fleet runtime self-contained. [EVerest software-in-the-loop guide](https://everest.github.io/latest/how-to-guides/getting-started/get-started-sw.html)
