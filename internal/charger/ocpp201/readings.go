package ocpp201

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

var Statuses = []string{"Available", "Occupied", "Reserved", "Unavailable", "Faulted"}

func StateForStatus(status string) string {
	switch status {
	case "Available":
		return "idle"
	case "Unavailable":
		return "unavailable"
	case "Faulted":
		return "faulted"
	}
	return ""
}

type statusNotification struct {
	Timestamp       time.Time `json:"timestamp"`
	ConnectorStatus string    `json:"connectorStatus"`
	EVSEID          int       `json:"evseId"`
	ConnectorID     int       `json:"connectorId"`
}

func connectorStatus(sim *core.Simulation, k *core.Connector) string {
	return availabilityStatus(sim.Device.Fault.Stops() || k.ReportedFault().Stops(),
		sim.Device.Inoperative || k.Parent.Inoperative || k.Inoperative || (k.Updating && k.Tx == nil), k.EV != nil)
}

func availabilityStatus(faulted, unavailable, occupied bool) string {
	switch {
	case faulted:
		return "Faulted"
	case unavailable:
		return "Unavailable"
	case occupied:
		return "Occupied"
	default:
		return "Available"
	}
}

func scopeStatus(sim *core.Simulation, scope model.Place) string {
	if scope.Connector != 0 {
		return connectorStatus(sim, sim.Outlet(scope))
	}
	faulted, unavailable := sim.Device.Fault.Stops(), sim.Device.Inoperative
	if group := sim.EVSEs[scope.EVSE]; group != nil {
		faulted, unavailable = faulted || group.Fault.Stops(), unavailable || group.Inoperative
	}
	var occupied, updating, busy bool
	for _, k := range sim.Connectors {
		if matches(scope, k.Place) {
			occupied = occupied || k.EV != nil
			updating = updating || k.Updating
			busy = busy || k.Tx != nil
		}
	}
	return availabilityStatus(faulted, unavailable || (updating && !busy), occupied)
}

func (c *Charger) initialStatuses() []statusNotification {
	now := time.Now().UTC()
	statuses := make([]statusNotification, 0, len(c.sim.Connectors))
	for _, k := range c.sim.Connectors {
		status := connectorStatus(&c.sim, k)
		c.outlets[k].lastStatus = status
		statuses = append(statuses, statusNotification{now, status, k.EVSE, k.Connector})
	}
	return statuses
}

func (c *Charger) reportStatuses(now time.Time) {
	for _, k := range c.sim.Connectors {
		p := c.outlets[k]
		if status := connectorStatus(&c.sim, k); status != p.lastStatus {
			p.lastStatus = status
			c.queueCall("StatusNotification", statusNotification{now.UTC(), status, k.EVSE, k.Connector})
		}
	}
}

func (c *Charger) State() core.State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.checkpoint(time.Now())
}

func (c *Charger) Snapshot() core.Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	snap := snapshot(c.ID(), &c.sim)
	snap.OCPP.BootStatus, snap.OCPP.BootRetryAt = c.bootStatus, c.bootRetryAt
	snap.MessagesSent, snap.MessagesReceived = c.sent.Load(), c.received.Load()
	for i, k := range c.sim.Connectors {
		if tx := c.outlets[k].tx; tx != nil {
			snap.Connectors[i].TransactionID, _ = json.Marshal(tx.ID)
		}
	}
	return snap
}

func snapshot(id string, sim *core.Simulation) core.Snapshot {
	s := core.Snapshot{
		ChargePointID: id, Connection: sim.Connection, Fault: sim.Device.Fault,
		Unavailable: sim.Device.Inoperative, OCPP: core.ChargerOCPP{Version: Protocol.Version},
		Connectors: make([]core.ConnectorSnapshot, 0, len(sim.Connectors)),
	}
	for _, k := range sim.Connectors {
		status := connectorStatus(sim, k)
		state := k.State()
		if status == "Faulted" || status == "Unavailable" {
			state = StateForStatus(status)
		}
		reading := core.ConnectorSnapshot{
			Place: k.Place, OCPP: core.ConnectorOCPP{EVSEID: k.EVSE, ConnectorID: k.Connector, Status: status},
			State: state, Fault: k.ReportedFault(), CablePlugged: k.EV != nil,
			CableLocked: k.CableLocked,
			TagAccepted: k.AcceptedTag, TransactionRunning: k.Tx != nil,
			PowerW: k.PowerW, MeterWh: k.MeterWh,
		}
		if k.EV != nil {
			soc := k.EV.State().SoC
			reading.SoC = &soc
		}
		s.Connectors = append(s.Connectors, reading)
	}
	return s
}

func SavedSnapshot(st *core.State, id string, m *model.Model, declared *core.Declared) core.Snapshot {
	sim := core.NewSimulation(m, 1)
	sim.Connection = core.Stopped
	if start := declared.Over(st, m); start != nil {
		restoreFacts(&sim, m, start)
	}
	return snapshot(id, &sim)
}

func restoreFacts(sim *core.Simulation, m *model.Model, state *core.State) {
	sim.Device.Fault, sim.Device.Inoperative = state.Fault, state.Inoperative
	if state.Firmware != "" {
		sim.Firmware = state.Firmware
	}
	for id, group := range sim.EVSEs {
		group.Fault = state.EVSEFaults[id]
		group.Inoperative = state.EVSEUnavailable[id]
	}
	for _, saved := range state.Connectors {
		if mc := m.Connector(saved.NativeID(m)); mc != nil {
			sim.Outlet(mc.Place()).Restore(saved)
		}
	}
}

func NativeReading(s core.Snapshot, connector int) (core.ConnectorSnapshot, error) {
	if len(s.Connectors) == 0 || s.Connectors[0].EVSE != s.Connectors[len(s.Connectors)-1].EVSE {
		return core.ConnectorSnapshot{}, errors.New("name the EVSE for this connector")
	}
	return s.At(s.Connectors[0].EVSE, connector)
}

func (c *Charger) ResolvePlace(evse, connector int, whole bool) (model.Place, core.ConnectorOCPP, error) {
	if evse == 0 && connector == 0 && whole {
		return model.Place{}, core.ConnectorOCPP{}, nil
	}
	s := c.Snapshot()
	var reading core.ConnectorSnapshot
	var err error
	if evse == 0 && connector != 0 {
		reading, err = NativeReading(s, connector)
	} else {
		reading, err = s.At(evse, connector)
	}
	return reading.Place, reading.OCPP, err
}

func NormalizeFault(f core.Fault) (core.Fault, error) {
	f.Kind = strings.TrimSpace(f.Kind)
	if f.Kind == "" && f.Code != "" {
		return f, fmt.Errorf("OCPP 2.0.1 needs a fault kind, such as ground-failure")
	}
	if !core.ValidFaultKind(f.Kind) {
		return f, fmt.Errorf("unknown fault kind %q", f.Kind)
	}
	return f, nil
}
