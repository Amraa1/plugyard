package charger

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

// Stopped is the connection state shown for a charger that is powered off.
const Stopped = "stopped"

// State is what a charger remembers while it is powered off: everything
// needed to come back as the same charger.
type State struct {
	// SavedAt is the moment the state was taken. After a power cut it is the
	// last moment the charger is known to have been delivering energy.
	SavedAt time.Time `json:"savedAt"`
	// Settings and OCPPConfig hold the changes the CSMS made.
	Settings   map[string]string `json:"settings,omitempty"`
	OCPPConfig map[string]string `json:"ocppConfig,omitempty"`
	Config     map[string]string `json:"config,omitempty"` // legacy native keys
	Connectors []ConnectorState  `json:"connectors"`
	// Outbox holds the messages still owed to the CSMS, in order.
	Outbox    []QueuedMessage `json:"outbox,omitempty"`
	NextTxRef int             `json:"nextTxRef,omitempty"`
	// Fault and Inoperative describe the charger as a whole, which OCPP
	// addresses as connector 0.
	Fault       *Fault         `json:"fault,omitempty"`
	EVSEFaults  map[int]*Fault `json:"evseFaults,omitempty"`
	Inoperative bool           `json:"inoperative,omitempty"`
	// AuthCache holds what the CSMS said about tags, when the authorization
	// cache is on.
	AuthCache map[string]v16.IDTagInfo `json:"authCache,omitempty"`
	// Profiles holds the charging profiles the CSMS installed.
	Profiles []InstalledProfile `json:"profiles,omitempty"`
	// Firmware is the firmware a firmware update installed. It is empty
	// while the charger runs the firmware of its model.
	Firmware string `json:"firmware,omitempty"`
}

// ConnectorState is the saved state of one connector.
type ConnectorState struct {
	ID int `json:"id,omitempty"` // legacy native address
	model.Place
	MeterWh float64 `json:"meterWh"`
	// EV is the EV plugged in, or nil.
	EV        *ev.State `json:"ev,omitempty"`
	Finishing bool      `json:"finishing,omitempty"`
	// Fault is the fault the connector has, or nil.
	Fault *Fault `json:"fault,omitempty"`
	// Inoperative says the CSMS has made the connector unavailable.
	Inoperative bool `json:"inoperative,omitempty"`
	// Tx is the open transaction, or nil. A charger that starts with one was
	// not shut down in an orderly way.
	Tx *TxState `json:"tx,omitempty"`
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

// TxState is the saved state of an open transaction.
type TxState struct {
	// Ref identifies the transaction inside the charger until the CSMS has
	// given it an ID.
	Ref         int             `json:"ref"`
	ID          int             `json:"id,omitempty"`
	IDTag       string          `json:"idTag"`
	TagType     string          `json:"type,omitempty"`
	ParentIDTag string          `json:"parentIdTag,omitempty"`
	Begin       *v16.MeterValue `json:"begin,omitempty"`
	EVFull      bool            `json:"evFull,omitempty"`
	// StartedAt is when the transaction started.
	StartedAt time.Time `json:"startedAt,omitzero"`
}

// QueuedMessage is a message still owed to the CSMS.
type QueuedMessage struct {
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload"`
	// TxRef, when not zero, names the transaction whose ID the message needs
	// and the CSMS has not given yet.
	TxRef int `json:"txRef,omitempty"`
}

// Snapshot describes a powered-off charger from its saved state and its
// declared state: each connector shows the status it will report when the
// charger starts. A nil state describes a charger that has never run, and a
// nil declared state one whose site file declares nothing.
func (s *State) Snapshot(chargePointID string, m *model.Model, declared *Declared) Snapshot {
	snap := Snapshot{
		ChargePointID: chargePointID, Connection: Stopped,
		OCPP:       ChargerOCPP{Version: m.OCPPVersion()},
		Connectors: make([]ConnectorSnapshot, 0, len(m.Connectors)),
	}
	// What the charger starts in: its saved state, with its declared state
	// in place of that where it speaks.
	start := declared.Over(s, m)
	if start == nil {
		start = &State{}
	}
	snap.Fault, snap.Unavailable = start.Fault, start.Inoperative

	for _, mc := range m.Connectors {
		k := ConnectorState{ID: mc.ID}
		for _, candidate := range start.Connectors {
			if candidate.NativeID(m) == mc.ID {
				k = candidate
			}
		}
		// A declared EV is a new arrival, and on a model that starts on
		// plug-in it brings a transaction, unless the charger has a fault.
		dk := declared.connector(m, mc.ID)
		arriving := dk != nil && dk.EV != nil && m.StartOn == model.StartOnPlug && !start.Fault.Stops()

		facts := connector{fault: k.Fault, evseFault: start.EVSEFaults[mc.Place().EVSE], inoperative: k.Inoperative, finishing: k.Finishing || k.Tx != nil}
		ks := ConnectorSnapshot{Place: mc.Place(), Fault: facts.reportedFault(), MeterWh: float64(int(k.MeterWh))}
		if k.EV != nil {
			facts.ev = ev.Restore(*k.EV)
			soc := k.EV.SoC
			ks.SoC = &soc
		}
		if arriving && !facts.reportedFault().Stops() && !k.Inoperative {
			facts.tx = &transaction{}
		}
		ks.State = facts.currentState()
		ks.CablePlugged = facts.ev != nil
		ks.OCPP = ConnectorOCPP{ConnectorID: mc.ID, Status: facts.currentStatus()}
		if ks.Fault != nil {
			ks.OCPP.ErrorCode = ks.Fault.OCPPCode()
		}
		snap.Connectors = append(snap.Connectors, ks)
	}
	return snap
}

// State returns the state of a running charger as of now.
func (c *Charger) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state(time.Now())
}

// state returns the charger's state as of now. The caller holds c.mu.
func (c *Charger) state(now time.Time) State {
	st := State{SavedAt: now, NextTxRef: c.nextTxRef, Fault: c.zero.fault, Inoperative: c.zero.inoperative, Firmware: c.installed}
	if len(c.authCache) > 0 {
		st.AuthCache = make(map[string]v16.IDTagInfo, len(c.authCache))
		for tag, info := range c.authCache {
			st.AuthCache[tag] = info
		}
	}
	st.Profiles = append(st.Profiles, c.profiles...)
	st.Settings, st.OCPPConfig = model.SplitConfiguration(c.overrides)
	for _, k := range c.connectors {
		c.advance(k, now)
		if k.evseFault != nil {
			if st.EVSEFaults == nil {
				st.EVSEFaults = map[int]*Fault{}
			}
			st.EVSEFaults[k.EVSE] = k.evseFault
		}
		// A connector due to become unavailable when its transaction ends
		// is saved as unavailable: the transaction does not outlive a stop.
		ks := ConnectorState{Place: k.Place, MeterWh: k.meterWh, Finishing: k.finishing, Fault: k.fault, Inoperative: k.inoperative || k.scheduled}
		if k.ev != nil {
			evState := k.ev.State()
			ks.EV = &evState
		}
		if tx := k.tx; tx != nil {
			ks.Tx = &TxState{
				Ref:         tx.ref,
				ID:          tx.id,
				IDTag:       tx.idTag,
				TagType:     tx.tagType,
				ParentIDTag: tx.parentIDTag,
				Begin:       tx.begin,
				EVFull:      tx.evFull,
				StartedAt:   tx.started,
			}
		}
		st.Connectors = append(st.Connectors, ks)
	}
	for _, m := range c.outbox {
		if m.volatile {
			continue
		}
		payload, err := json.Marshal(m.req)
		if err != nil {
			continue
		}
		st.Outbox = append(st.Outbox, QueuedMessage{Action: m.action, Payload: payload, TxRef: m.txRef})
	}
	return st
}

// restore brings the charger back to a saved state. It runs before the
// charger is powered on.
func (c *Charger) restore(st *State) {
	c.nextTxRef = st.NextTxRef
	c.installed = st.Firmware
	c.zero.fault, c.zero.inoperative = st.Fault, st.Inoperative
	c.zero.status, c.zero.code = c.zero.currentStatus(), c.zero.errorCode()
	for tag, info := range st.AuthCache {
		c.authCache[tag] = info
	}
	for key, value := range model.MergeConfiguration(st.Config, st.Settings, st.OCPPConfig) {
		c.overrides[key] = value
		c.config[key] = value
	}

	// A TxProfile ended with its transaction, which does not outlive a stop.
	for _, p := range st.Profiles {
		if p.Profile.ChargingProfilePurpose != v16.PurposeTx {
			c.profiles = append(c.profiles, p)
		}
	}

	for _, q := range st.Outbox {
		var req any
		switch q.Action {
		case v16.ActionStartTransaction:
			req = &v16.StartTransactionRequest{}
		case v16.ActionStopTransaction:
			req = &v16.StopTransactionRequest{}
		case v16.ActionMeterValues:
			req = &v16.MeterValuesRequest{}
		default:
			continue
		}
		if json.Unmarshal(q.Payload, req) != nil {
			continue
		}
		c.outbox = append(c.outbox, &outMsg{action: q.Action, req: req, txRef: q.TxRef})
	}

	for _, k := range c.connectors {
		k.evseFault = st.EVSEFaults[k.EVSE]
		k.status, k.code = k.currentStatus(), k.errorCode()
	}
	for _, ks := range st.Connectors {
		k, err := c.connector(ks.NativeID(c.cfg.Model))
		if err != nil {
			continue
		}
		k.meterWh = ks.MeterWh
		k.finishing = ks.Finishing
		k.fault, k.inoperative = ks.Fault, ks.Inoperative
		if ks.EV != nil {
			k.ev = ev.Restore(*ks.EV)
		}

		// A transaction still open in the saved state means the charger lost
		// power: it could not end the transaction then, so it does now, with
		// the last reading it saved.
		if tx := ks.Tx; tx != nil {
			var data []v16.MeterValue
			if tx.Begin != nil {
				data = append(data, *tx.Begin)
				if end := c.sample(k, c.configMeasurands("StopTxnSampledData"), v16.ContextTransactionEnd, st.SavedAt); end != nil {
					data = append(data, *end)
				}
			}
			m := &outMsg{
				action: v16.ActionStopTransaction,
				req: &v16.StopTransactionRequest{
					MeterStop:       int(k.meterWh),
					Timestamp:       v16.Time{Time: st.SavedAt},
					TransactionID:   tx.ID,
					Reason:          v16.ReasonPowerLoss,
					TransactionData: data,
				},
			}
			if tx.ID == 0 && c.startPending(tx.Ref) {
				m.txRef = tx.Ref
			}
			c.outbox = append(c.outbox, m)
			k.finishing = k.ev != nil

			if tx.ID != 0 {
				c.recovered = append(c.recovered, fmt.Sprintf("connector %d: transaction %d was cut short by a power loss", k.id, tx.ID))
			} else {
				c.recovered = append(c.recovered, fmt.Sprintf("connector %d: a transaction was cut short by a power loss", k.id))
			}
		}
		k.status, k.code = k.currentStatus(), k.errorCode()
	}
}

// startPending reports whether the StartTransaction of the transaction with
// the given reference is still waiting for the CSMS. The caller holds c.mu.
func (c *Charger) startPending(ref int) bool {
	for _, m := range c.outbox {
		if m.action == v16.ActionStartTransaction && m.txRef == ref {
			return true
		}
	}
	return false
}

// flush saves the charger's state if it has changed. The caller holds c.mu.
func (c *Charger) flush() {
	if !c.dirty {
		return
	}
	c.dirty = false
	if c.cfg.Save == nil || c.killed || c.off {
		return
	}
	now := time.Now()
	interval := c.configSeconds("MeterSaveInterval")
	if interval <= 0 {
		interval = defaultMeterSaveInterval
	}
	c.nextSave = now.Add(interval)
	if err := c.cfg.Save(c.state(now)); err != nil {
		c.event("could not save the charger's state: %v", err)
	}
}

// unlock saves the state if needed and releases c.mu.
func (c *Charger) unlock() {
	c.flush()
	c.mu.Unlock()
}
