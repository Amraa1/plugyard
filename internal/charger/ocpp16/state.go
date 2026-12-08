package ocpp16

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/ev"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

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
func SavedSnapshot(s *State, chargePointID string, m *model.Model, declared *Declared) Snapshot {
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
	snap.Fault, snap.Unavailable = normalizeLegacyFault(start.Fault), start.Inoperative

	for _, mc := range m.Connectors {
		k := ConnectorState{ID: mc.ID}
		for _, candidate := range start.Connectors {
			if candidate.NativeID(m) == mc.ID {
				k = candidate
			}
		}
		// A declared EV is a new arrival, and on a model that starts on
		// plug-in it brings a transaction, unless the charger has a fault.
		dk := declared.AtConnector(m, mc.ID)
		arriving := dk != nil && dk.EV != nil && m.StartOn == model.StartOnPlug && !snap.Fault.Stops()

		facts := connector{Connector: &core.Connector{
			Fault: normalizeLegacyFault(k.Fault), Parent: &core.EVSE{Fault: normalizeLegacyFault(start.EVSEFaults[mc.Place().EVSE])},
			Inoperative: k.Inoperative, Finishing: k.Finishing || k.Tx != nil,
		}}
		ks := ConnectorSnapshot{Place: mc.Place(), Fault: facts.ReportedFault(), MeterWh: float64(int(k.MeterWh))}
		if k.EV != nil {
			facts.EV = ev.Restore(*k.EV)
			soc := k.EV.SoC
			ks.SoC = &soc
		}
		if arriving && !facts.ReportedFault().Stops() && !k.Inoperative {
			facts.Tx = &TxState{}
			facts.Delivering = true
		}
		ks.State = facts.State()
		ks.CablePlugged = facts.EV != nil
		ks.OCPP = ConnectorOCPP{ConnectorID: mc.ID, Status: facts.currentStatus()}
		if ks.Fault != nil {
			ks.OCPP.ErrorCode = faultCode(ks.Fault)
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
	for _, k := range c.connectors {
		c.advance(k, now)
	}
	st := c.simulation.Checkpoint(now)
	recovery := recoveryState{NextTxRef: c.nextTxRef, AuthCache: c.authCache, Profiles: c.profiles}
	st.Settings, recovery.Config = SplitConfiguration(c.overrides)
	for _, k := range c.connectors {
		if tx := k.tx; tx != nil {
			if recovery.Transactions == nil {
				recovery.Transactions = map[int]transactionRecovery{}
			}
			recovery.Transactions[tx.Ref] = transactionRecovery{ID: tx.id, ParentIDTag: tx.parentIDTag, Begin: tx.begin}
		}
	}
	for _, m := range c.outbox {
		if m.volatile {
			continue
		}
		payload, err := json.Marshal(m.req)
		if err != nil {
			continue
		}
		recovery.Outbox = append(recovery.Outbox, QueuedMessage{Action: m.action, Payload: payload, TxRef: m.txRef})
	}
	st.Adapter = recovery.record()
	return st
}

// restore brings the charger back to a saved state. It runs before the
// charger is powered on.
func (c *Charger) restore(st *State) error {
	recovery, err := recoverAdapter(st)
	if err != nil {
		return err
	}
	c.nextTxRef = recovery.NextTxRef
	c.simulation.Firmware = st.Firmware
	c.zero.Fault, c.zero.Inoperative = normalizeLegacyFault(st.Fault), st.Inoperative
	c.zero.status, c.zero.code = c.zero.currentStatus(), c.zero.errorCode()
	for tag, info := range recovery.AuthCache {
		c.authCache[tag] = info
	}
	for key, value := range mergeConfiguration(nil, st.Settings, recovery.Config) {
		c.overrides[key] = value
		c.config[key] = value
	}

	// A TxProfile ended with its transaction, which does not outlive a stop.
	for _, p := range recovery.Profiles {
		if p.Profile.ChargingProfilePurpose != v16.PurposeTx {
			c.profiles = append(c.profiles, p)
		}
	}

	if hasRecovery(st) {
		// Saved 1.6 profiles are scoped by native ID. Map them onto the
		// current topology, which may have been edited while powered off.
		c.rebuildProfiles()
	} else if st.Adapter == nil {
		for _, p := range st.Profiles {
			if p.Scope != core.TransactionLimit {
				c.simulation.Profiles = append(c.simulation.Profiles, p)
			}
		}
	}
	for _, q := range recovery.Outbox {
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

	for id, e := range c.simulation.EVSEs {
		e.Fault = normalizeLegacyFault(st.EVSEFaults[id])
	}
	for _, k := range c.connectors {
		k.status, k.code = k.currentStatus(), k.errorCode()
	}
	for _, ks := range st.Connectors {
		k, err := c.connector(ks.NativeID(c.cfg.Model))
		if err != nil {
			continue
		}
		ks.Fault = normalizeLegacyFault(ks.Fault)
		k.Restore(ks)

		// A transaction still open in the saved state means the charger lost
		// power: it could not end the transaction then, so it does now, with
		// the last reading it saved.
		if tx := ks.Tx; tx != nil && hasRecovery(st) {
			wire := recovery.Transactions[tx.Ref]
			var data []v16.MeterValue
			if wire.Begin != nil {
				data = append(data, *wire.Begin)
				if end := c.sample(k, c.configMeasurands("StopTxnSampledData"), v16.ContextTransactionEnd, st.SavedAt); end != nil {
					data = append(data, *end)
				}
			}
			m := &outMsg{
				action: v16.ActionStopTransaction,
				req: &v16.StopTransactionRequest{
					MeterStop:       int(k.MeterWh),
					Timestamp:       v16.Time{Time: st.SavedAt},
					TransactionID:   wire.ID,
					Reason:          v16.ReasonPowerLoss,
					TransactionData: data,
				},
			}
			if wire.ID == 0 && c.startPending(tx.Ref) {
				m.txRef = tx.Ref
			}
			c.outbox = append(c.outbox, m)
			if wire.ID != 0 {
				c.recovered = append(c.recovered, fmt.Sprintf("connector %d: transaction %d was cut short by a power loss", k.id, wire.ID))
			} else {
				c.recovered = append(c.recovered, fmt.Sprintf("connector %d: a transaction was cut short by a power loss", k.id))
			}
		}
		k.status, k.code = k.currentStatus(), k.errorCode()
	}
	return nil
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
	if c.cfg.Save == nil || c.killed || c.simulation.PoweredOff() {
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
