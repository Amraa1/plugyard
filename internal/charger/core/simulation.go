package core

import (
	"time"

	"github.com/Amraa1/plugyard/internal/ev"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

const NoLimit = -1

// Connector holds the facts of one outlet. The charger serializes updates
// to the simulation and its adapter before queuing any protocol effects.
type Connector struct {
	model.Place
	Parent      *EVSE
	MaxPower    float64
	Fault       *Fault
	Inoperative bool
	Scheduled   bool
	Updating    bool
	MeterWh     float64
	PowerW      float64
	Advanced    time.Time
	LimitW      float64
	OfferedW    float64
	HeldByEVSE  bool
	HeldByEV    bool
	EV          *ev.EV
	CableLocked bool
	AcceptedTag bool
	Tx          *TxState
	Delivering  bool
	Finishing   bool
	Renewal     *Renewal
}

// EVSE groups the outlets which share one energy supply.
type EVSE struct {
	Connectors  []*Connector
	Fault       *Fault
	Inoperative bool
}

func NewConnector(place model.Place, maxPower float64) *Connector {
	return &Connector{Place: place, MaxPower: maxPower, OfferedW: maxPower, LimitW: NoLimit}
}

func (k *Connector) InUse() bool {
	return k.EV != nil || k.AcceptedTag || k.Tx != nil
}

// ReportedFault gives a stopping fault precedence, otherwise the narrower fault.
func (k *Connector) ReportedFault() *Fault {
	var evseFault *Fault
	if k.Parent != nil {
		evseFault = k.Parent.Fault
	}
	if k.Fault.Stops() || (k.Fault != nil && !evseFault.Stops()) {
		return k.Fault
	}
	return evseFault
}

func (k *Connector) Plug(params ev.Params) {
	k.EV = ev.New(params)
	k.Finishing = false
	k.Renewal = nil
}

func (k *Connector) Unplug() {
	k.EV = nil
	k.CableLocked = false
	k.Finishing = false
	k.Renewal = nil
}

func (k *Connector) BeginTransaction(tx *TxState) {
	k.Tx = tx
	k.Finishing = false
	k.Advanced = tx.StartedAt
}

// State derives Plugyard's reading from the connector's facts.
func (k *Connector) State() string {
	switch {
	case k.ReportedFault().Stops():
		return "faulted"
	case k.Tx != nil && k.HeldByEV:
		return "suspended-ev"
	case k.Tx != nil && k.HeldByEVSE:
		return "suspended-evse"
	case k.Delivering:
		return "charging"
	case k.Tx != nil:
		return "started"
	case k.Inoperative || k.Updating:
		return "unavailable"
	case k.EV != nil && k.Finishing:
		return "finished"
	case k.EV != nil:
		return "plugged"
	case k.AcceptedTag:
		return "authorized"
	default:
		return "idle"
	}
}

// EndTransaction clears the facts as an adapter ends a transaction.
func (k *Connector) EndTransaction() {
	k.Tx = nil
	k.Finishing = k.EV != nil
	if k.Scheduled {
		k.Scheduled = false
		k.Inoperative = true
	}
}

// Simulation owns energy accumulation and the limits the adapter installs.
type Simulation struct {
	Connectors     []*Connector
	EVSEs          map[int]*EVSE
	Device         *Connector
	Firmware       string
	Connection     string
	Powered        bool
	NetworkDown    bool
	Profiles       []ChargingProfile
	Speed          float64
	voltage        float64
	phases         int
	started        bool
	netTimer       *time.Timer
	networkChanged chan struct{}
}

func NewSimulation(m *model.Model, speed float64) Simulation {
	voltage, phases := m.Supply()
	s := Simulation{
		EVSEs:          make(map[int]*EVSE, len(m.EVSEs)),
		Device:         NewConnector(model.Place{}, 0),
		Connection:     Connecting,
		Speed:          speed,
		voltage:        voltage,
		phases:         phases,
		networkChanged: make(chan struct{}, 1),
	}
	for _, mc := range m.Connectors {
		k := NewConnector(mc.Place(), float64(mc.MaxPower))
		e := s.EVSEs[k.EVSE]
		if e == nil {
			e = &EVSE{}
			s.EVSEs[k.EVSE] = e
		}
		k.Parent = e
		e.Connectors = append(e.Connectors, k)
		s.Connectors = append(s.Connectors, k)
	}
	return s
}

// PowerOn starts a fresh charger once. The caller holds the charger lock.
func (s *Simulation) PowerOn() bool {
	if s.started {
		return false
	}
	s.started, s.Powered = true, true
	return true
}

func (s *Simulation) PoweredOff() bool { return s.started && !s.Powered }

func (s *Simulation) Outlet(place model.Place) *Connector {
	if group := s.EVSEs[place.EVSE]; group != nil {
		for _, k := range group.Connectors {
			if k.Place == place {
				return k
			}
		}
	}
	return nil
}

func (s *Simulation) SiblingInUse(k *Connector) bool {
	for _, other := range k.Parent.Connectors {
		if other != k && other.InUse() {
			return true
		}
	}
	return false
}

// Advance brings the meter and EV to now and reports whether the limit changed.
func (s *Simulation) Advance(k *Connector, now time.Time) bool {
	changed := s.ApplyLimit(k, now)
	s.AdvanceOffered(k, now)
	return changed
}

// AdvanceOffered accumulates energy using the offer in force since the last update.
func (s *Simulation) AdvanceOffered(k *Connector, now time.Time) {
	elapsed := now.Sub(k.Advanced)
	k.Advanced = now
	if !k.Delivering || k.EV == nil || k.HeldByEV {
		return
	}
	// Only charging runs faster with speed. Protocol timers use real time.
	simulated := time.Duration(float64(elapsed) * s.Speed)
	if simulated > 0 {
		energy := k.EV.ChargeWithin(k.MaxPower, k.OfferedW, simulated)
		k.MeterWh += energy
		k.PowerW = energy / simulated.Hours()
	}
}

// Renewal tracks when a declared EV leaves and its replacement arrives.
type Renewal struct {
	EV       DeclaredEV
	LeaveAt  time.Time
	ArriveAt time.Time
}

type EVChange int

const (
	EVUnchanged EVChange = iota
	EVArrived
	EVDeparted
)

func (s *Simulation) Renew(k *Connector, now time.Time) EVChange {
	r := k.Renewal
	if r == nil {
		return EVUnchanged
	}
	switch {
	case k.EV == nil:
		if !now.Before(r.ArriveAt) && !s.SiblingInUse(k) {
			k.EV = ev.New(r.EV.Params)
			r.ArriveAt = time.Time{}
			return EVArrived
		}
	case k.Tx != nil || !k.EV.Full():
		r.LeaveAt = time.Time{}
	case r.LeaveAt.IsZero():
		r.LeaveAt = now.Add(r.EV.Renew)
	case !now.Before(r.LeaveAt):
		k.EV, k.Finishing = nil, false
		r.LeaveAt, r.ArriveAt = time.Time{}, now.Add(r.EV.Renew)
		return EVDeparted
	}
	return EVUnchanged
}
