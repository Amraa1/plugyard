package core

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/ev"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

const Stopped = "stopped"

// State is one checkpoint of the charger's durable facts and adapter recovery.
type State struct {
	SavedAt           time.Time         `json:"savedAt"`
	Settings          map[string]string `json:"settings,omitempty"`
	Connectors        []ConnectorState  `json:"connectors"`
	Fault             *Fault            `json:"fault,omitempty"`
	EVSEFaults        map[int]*Fault    `json:"evseFaults,omitempty"`
	EVSEUnavailable   map[int]bool      `json:"evseUnavailable,omitempty"`
	Inoperative       bool              `json:"inoperative,omitempty"`
	Firmware          string            `json:"firmware,omitempty"`
	FirmwareInstalled bool              `json:"firmwareInstalled,omitempty"`
	Profiles          []ChargingProfile `json:"chargingProfiles,omitempty"`
	Adapter           *AdapterState     `json:"adapter,omitempty"`
}

// AdapterState is saved atomically with the core. Only the matching adapter
// interprets its recovery record.
type AdapterState struct {
	Version string          `json:"version"`
	Data    json.RawMessage `json:"data"`
}

type ConnectorState struct {
	// ID is accepted from older saved sites. Current saves address facts by Place.
	ID int `json:"id,omitempty"`
	model.Place
	MeterWh     float64   `json:"meterWh"`
	EV          *ev.State `json:"ev,omitempty"`
	CableLocked bool      `json:"cableLocked,omitempty"`
	Finishing   bool      `json:"finishing,omitempty"`
	Fault       *Fault    `json:"fault,omitempty"`
	Inoperative bool      `json:"inoperative,omitempty"`
	Tx          *TxState  `json:"tx,omitempty"`
}

func (s ConnectorState) NativeID(m *model.Model) int {
	if s.EVSE == 0 {
		return s.ID
	}
	if mc := m.NativeConnector(s.Place); mc != nil {
		return mc.ID
	}
	return -1
}

// TxState records the facts of an open transaction at the time of the save.
type TxState struct {
	Ref       int       `json:"ref"`
	IDTag     string    `json:"tag"`
	TagType   string    `json:"type,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
}

// Checkpoint captures portable facts after the caller has advanced the meters.
func (s *Simulation) Checkpoint(now time.Time) State {
	st := State{
		SavedAt: now, Fault: s.Device.Fault, Inoperative: s.Device.Inoperative,
		Firmware: s.Firmware, FirmwareInstalled: s.Firmware != "", Profiles: slices.Clone(s.Profiles),
		Connectors: make([]ConnectorState, 0, len(s.Connectors)),
	}
	for id, e := range s.EVSEs {
		if e.Inoperative {
			if st.EVSEUnavailable == nil {
				st.EVSEUnavailable = make(map[int]bool)
			}
			st.EVSEUnavailable[id] = true
		}
		if e.Fault != nil {
			if st.EVSEFaults == nil {
				st.EVSEFaults = map[int]*Fault{}
			}
			st.EVSEFaults[id] = e.Fault
		}
	}
	for _, k := range s.Connectors {
		// A scheduled change takes effect when the open transaction ends.
		ks := ConnectorState{
			Place: k.Place, MeterWh: k.MeterWh, Finishing: k.Finishing,
			Fault: k.Fault, Inoperative: k.Inoperative || k.Scheduled, CableLocked: k.CableLocked,
		}
		if k.EV != nil {
			value := k.EV.State()
			ks.EV = &value
		}
		if k.Tx != nil {
			tx := *k.Tx
			ks.Tx = &tx
		}
		st.Connectors = append(st.Connectors, ks)
	}
	return st
}

func (k *Connector) Restore(ks ConnectorState) {
	k.MeterWh = ks.MeterWh
	k.Finishing = ks.Finishing
	k.Fault, k.Inoperative = ks.Fault, ks.Inoperative
	k.CableLocked = ks.CableLocked
	if ks.EV != nil {
		k.EV = ev.Restore(*ks.EV)
	}
	if ks.Tx != nil {
		k.Finishing = k.EV != nil
	}
}
