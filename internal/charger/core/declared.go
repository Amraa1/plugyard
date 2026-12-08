package core

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/ev"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

// Declared is the declared state of a charger: the state its site file says
// it is in each time it powers on. Where it speaks, it takes the place of
// the saved state (ADR 0009).
type Declared struct {
	// Connection is Offline for a charger that powers on with its network
	// connection taken down, Stopped for one its site leaves powered off,
	// and empty otherwise.
	Connection string `json:"connection,omitempty"`
	// Connectors holds the connectors the site file lists, in the order of
	// their numbers. A connector that is not listed follows the saved
	// state.
	Connectors    []DeclaredConnector `json:"connectors,omitempty"`
	Fault         *Fault              `json:"fault,omitempty"`
	FaultDeclared bool                `json:"faultDeclared,omitempty"`
}

// DeclaredConnector is the declared state of one connector. It is declared
// whole: without an EV nothing is plugged in, and without a fault there is
// none.
type DeclaredConnector struct {
	// ID is a legacy native connector number. A zero Place and ID addresses the charger.
	ID int `json:"id,omitempty"`
	model.Place
	WholeEVSE bool        `json:"wholeEVSE,omitempty"`
	EV        *DeclaredEV `json:"ev,omitempty"`
	Fault     *Fault      `json:"fault,omitempty"`
}

func (d DeclaredConnector) NativeID(m *model.Model) int {
	return (ConnectorState{ID: d.ID, Place: d.Place}).NativeID(m)
}

// DeclaredEV is an EV a site file declares to be plugged in.
type DeclaredEV struct {
	// Preset names the EV preset the EV is made from.
	Preset string `json:"preset"`
	// Params is that EV in full, as the presets stood when the site file
	// was read.
	Params ev.Params `json:"params"`
	// Renew, when above zero, has the EV renewed once it is done: it leaves
	// that long after it is full with no transaction, and a fresh one
	// arrives that long after it left. It is real time, whatever the speed.
	Renew time.Duration `json:"renew,omitempty"`
}

// Empty reports whether nothing is declared.
func (d *Declared) Empty() bool {
	return d == nil || (d.Connection == "" && !d.FaultDeclared && len(d.Connectors) == 0)
}

// Stopped reports whether the charger is declared to be left powered off.
func (d *Declared) Stopped() bool {
	return d != nil && d.Connection == Stopped
}

// connector returns what is declared for a connector, where 0 stands for
// the charger as a whole, or nil when the connector is not listed.
func (d *Declared) AtConnector(m *model.Model, id int) *DeclaredConnector {
	if d == nil {
		return nil
	}
	for i := range d.Connectors {
		if d.Connectors[i].NativeID(m) == id {
			return &d.Connectors[i]
		}
	}
	return nil
}

// Over returns the saved state of a charger that is powered off as it will
// stand once the declared state has taken its place: what the charger
// starts in. A transaction left open on a declared connector is left out,
// since it ends when the charger starts. Neither argument is changed, and
// s may be nil for a charger that has never run.
func (d *Declared) Over(s *State, m *model.Model) *State {
	if d == nil || (!d.FaultDeclared && len(d.Connectors) == 0) {
		return s
	}
	var out State
	if s != nil {
		out = *s
		out.Connectors = slices.Clone(s.Connectors)
		out.EVSEFaults = maps.Clone(s.EVSEFaults)
	}
	if d.FaultDeclared {
		out.Fault = d.Fault
	}
	for _, dk := range d.Connectors {
		id := dk.NativeID(m)
		if id == 0 {
			out.Fault = dk.Fault
			continue
		}
		i := slices.IndexFunc(out.Connectors, func(ks ConnectorState) bool { return ks.NativeID(m) == id })
		if i < 0 {
			out.Connectors = append(out.Connectors, ConnectorState{ID: dk.ID, Place: dk.Place})
			i = len(out.Connectors) - 1
		}
		ks := &out.Connectors[i]
		if dk.WholeEVSE {
			if out.EVSEFaults == nil {
				out.EVSEFaults = make(map[int]*Fault)
			}
			out.EVSEFaults[dk.EVSE] = dk.Fault
			for j := range out.Connectors {
				sibling := &out.Connectors[j]
				mc := m.Connector(sibling.NativeID(m))
				if mc != nil && mc.Place().EVSE == dk.EVSE {
					sibling.EV, sibling.Finishing, sibling.Tx, sibling.CableLocked = nil, false, nil, false
				}
			}
		} else {
			ks.Fault, ks.EV, ks.Finishing, ks.Tx, ks.CableLocked = dk.Fault, nil, false, nil, false
		}
		if dk.EV != nil {
			ks.EV = &ev.State{Params: dk.EV.Params, SoC: dk.EV.Params.SoC}
		}
	}
	return &out
}

// Check lists what is wrong with a declared state for a charger of the
// given model.
func (d *Declared) Check(m *model.Model, normalizeFault func(Fault) (Fault, error)) []error {
	if d == nil {
		return nil
	}
	var problems []error
	problem := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf(format, args...))
	}

	switch d.Connection {
	case "", Offline, Stopped:
	default:
		problem("connection: %q is not understood; use %s or %s", d.Connection, Offline, Stopped)
	}

	seen := map[int]bool{}
	occupied := map[int]bool{}
	declaredEVSE := map[int]bool{}
	for _, dk := range d.Connectors {
		if dk.WholeEVSE {
			declaredEVSE[dk.EVSE] = true
		}
	}
	if d.Fault != nil {
		if _, err := normalizeFault(*d.Fault); err != nil {
			problem("fault: %v", err)
		}
	}
	for _, dk := range d.Connectors {
		id := dk.NativeID(m)
		at := "connectors." + strconv.Itoa(id)
		if dk.EVSE != 0 {
			at = "evses." + strconv.Itoa(dk.EVSE)
		}
		switch {
		case dk.WholeEVSE && dk.EVSE < 1:
			problem("%s: a whole EVSE declaration needs an EVSE address", at)
			continue
		case seen[id] || (id == 0 && d.FaultDeclared):
			problem("%s: the connector is listed twice", at)
			continue
		case id != 0 && !hasConnector(m, id):
			problem("%s: the model has no connector %d; it has %s", at, id, connectorNumbers(m))
			continue
		}
		seen[id] = true
		if mc := m.Connector(id); mc != nil && !dk.WholeEVSE && declaredEVSE[mc.Place().EVSE] {
			problem("%s: this connector is part of an EVSE already declared as a whole", at)
		}

		if dk.Fault != nil {
			if _, err := normalizeFault(*dk.Fault); err != nil {
				problem("%s: fault: %v", at, err)
			}
		}
		switch {
		case dk.EV == nil:
		case id == 0:
			problem("%s: ev: connector 0 is the charger as a whole, which no EV plugs into; name a connector", at)
		default:
			if mc := m.Connector(id); mc != nil {
				evse := mc.Place().EVSE
				if occupied[evse] {
					problem("%s: EVSE %d already has a declared EV", at, evse)
				}
				occupied[evse] = true
			}
			if err := dk.EV.Params.Validate(); err != nil {
				problem("%s: ev: %v", at, err)
			}
			if dk.EV.Renew < 0 {
				problem("%s: renew: the time must be above 0", at)
			}
		}
	}
	return problems
}

func hasConnector(m *model.Model, id int) bool {
	return slices.ContainsFunc(m.Connectors, func(mc model.Connector) bool { return mc.ID == id })
}

// connectorNumbers lists a model's connectors in words: "1", "1 and 2".
func connectorNumbers(m *model.Model) string {
	numbers := make([]string, 0, len(m.Connectors))
	for _, mc := range m.Connectors {
		numbers = append(numbers, strconv.Itoa(mc.ID))
	}
	if len(numbers) < 2 {
		return strings.Join(numbers, "")
	}
	return strings.Join(numbers[:len(numbers)-1], ", ") + " and " + numbers[len(numbers)-1]
}

// ApplyDeclared replaces physical facts named by the site at power-on.
// The adapter handles any transactions caused by the fresh EV arrivals.
func (s *Simulation) ApplyDeclared(d *Declared, m *model.Model) {
	if d.Connection == Offline {
		s.NetworkDown = true
		s.Connection = Offline
	}
	if d.FaultDeclared {
		s.Device.Fault = d.Fault
	}
	for _, dk := range d.Connectors {
		id := dk.NativeID(m)
		if id == 0 {
			s.Device.Fault = dk.Fault
			continue
		}
		mc := m.Connector(id)
		if mc == nil {
			continue
		}
		k := s.Outlet(mc.Place())
		if dk.WholeEVSE {
			k.Parent.Fault = dk.Fault
			for _, outlet := range k.Parent.Connectors {
				outlet.Unplug()
			}
		} else {
			k.Fault = dk.Fault
		}
		k.Unplug()
		if dk.EV != nil {
			k.Plug(dk.EV.Params)
			if dk.EV.Renew > 0 {
				k.Renewal = &Renewal{EV: *dk.EV}
			}
		}
	}
}
