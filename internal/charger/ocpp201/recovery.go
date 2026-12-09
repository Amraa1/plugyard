package ocpp201

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
)

type outbound struct {
	Action   string
	Body     any
	Attempts int
}

type recovery struct {
	Transactions map[int]transaction `json:"transactions,omitempty"`
	Events       []transactionEvent  `json:"events,omitempty"`
	Overrides    map[string]string   `json:"overrides,omitempty"`
	Scheduled    []model.Place       `json:"scheduled,omitempty"`
	Security     []securityEvent     `json:"security,omitempty"`
	FaultEvents  []notifyEvent       `json:"faultEvents,omitempty"`
	NextEventID  int                 `json:"nextEventId,omitempty"`
	Profiles     []installedProfile  `json:"profiles,omitempty"`
}

func keepsAcrossDisconnect(action string) bool {
	switch action {
	case "TransactionEvent", "SecurityEventNotification", "NotifyEvent", firmwareNotification, logNotification:
		return true
	default:
		return false
	}
}

func (c *Charger) queueCall(action string, body any) {
	if !keepsAcrossDisconnect(action) &&
		(c.sim.Connection != core.Online || c.sim.NetworkDown) {
		return
	}
	c.queue = append(c.queue, &outbound{Action: action, Body: body})
	signal(c.wake)
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (c *Charger) disconnect() {
	now := time.Now()
	for _, k := range c.outlets {
		if k.remotePending != nil {
			k.remotePending = nil
			c.resumePlugStart(k, now)
		}
	}
	c.queue = slices.DeleteFunc(c.queue, func(msg *outbound) bool {
		event, ok := msg.Body.(*transactionEvent)
		if ok {
			event.Offline = true
		}
		return !keepsAcrossDisconnect(msg.Action)
	})
	c.save(now)
}

func (c *Charger) sendNext(ctx context.Context, conn *ocppj.Conn) (time.Duration, error) {
	c.mu.Lock()
	if len(c.queue) == 0 {
		c.mu.Unlock()
		return 0, nil
	}
	msg := c.queue[0]
	c.mu.Unlock()
	var reply authResponse
	err := c.call(ctx, conn, msg.Action, msg.Body, &reply)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		var callError *ocppj.CallError
		if !errors.As(err, &callError) {
			return 0, err
		}
		msg.Attempts++
		attempts, _ := strconv.Atoi(c.values["transactionMessageAttempts"])
		if msg.Action == "SecurityEventNotification" || (msg.Action == "TransactionEvent" && msg.Attempts < attempts) {
			c.event("retrying %s after CSMS error: %v", msg.Action, err)
			return max(c.seconds("transactionMessageRetryInterval"), time.Millisecond), nil
		}
		c.event("CSMS refused %s: %v", msg.Action, err)
	}
	c.queue = slices.Delete(c.queue, 0, 1)
	if activation, ok := msg.Body.(firmwareActivation); ok && c.beginFirmwareReboot(activation.update) {
		return 0, core.ErrReboot
	}
	switch event := msg.Body.(type) {
	case *transactionEvent:
		now := time.Now()
		if c.values["stopOnInvalidTag"] == "true" && event.EventType != "Ended" &&
			event.Token != nil && reply.IDTokenInfo.Status != "" && reply.IDTokenInfo.Status != "Accepted" {
			for _, k := range c.outlets {
				if k.tx != nil && k.tx.ID == event.Info.ID && k.token != nil && *k.token == *event.Token {
					c.deauthorize(k, now, "Deauthorized", "DeAuthorized")
					break
				}
			}
		}
		c.save(now)
	case *securityEvent, *notifyEvent:
		c.save(time.Now())
	}
	if len(c.queue) > 0 {
		signal(c.wake)
	}
	return 0, nil
}

func (c *Charger) checkpoint(now time.Time) core.State {
	state := c.sim.Checkpoint(now)
	record := recovery{
		Transactions: make(map[int]transaction), Scheduled: c.pendingAvailability, NextEventID: c.nextEventID, Profiles: c.profiles,
	}
	for _, k := range c.outlets {
		if k.tx != nil {
			record.Transactions[k.Tx.Ref] = *k.tx
		}
	}
	for _, msg := range c.queue {
		switch event := msg.Body.(type) {
		case *transactionEvent:
			record.Events = append(record.Events, *event)
		case *securityEvent:
			record.Security = append(record.Security, *event)
		case *notifyEvent:
			record.FaultEvents = append(record.FaultEvents, *event)
		}
	}
	state.Settings, record.Overrides = SplitConfiguration(c.overrides)
	data, err := json.Marshal(record)
	if err != nil {
		panic(err) // recovery contains only serializable data
	}
	state.Adapter = &core.AdapterState{Version: Protocol.Version, Data: data}
	return state
}

func (c *Charger) save(now time.Time) {
	interval := c.seconds("meterSaveInterval")
	c.nextSave = time.Time{}
	if c.cfg.Save == nil || c.killed {
		return
	}
	for _, k := range c.outlets {
		c.advance(k, now)
	}
	if interval > 0 {
		c.nextSave = now.Add(interval)
	}
	if err := c.cfg.Save(c.checkpoint(now)); err != nil {
		c.event("could not save the charger: %v", err)
	}
}

func decodeRecovery(s *core.State) (recovery, error) {
	var record recovery
	if s != nil && s.Adapter != nil && s.Adapter.Version == Protocol.Version {
		if err := json.Unmarshal(s.Adapter.Data, &record); err != nil {
			return record, fmt.Errorf("could not restore OCPP 2.0.1 state: %w", err)
		}
	}
	return record, nil
}

func (c *Charger) restore(s *core.State) error {
	if s == nil {
		return nil
	}
	r, err := decodeRecovery(s)
	if err != nil {
		return err
	}
	for key, value := range s.Settings {
		if _, known := c.values[key]; known {
			c.values[key], c.overrides[key] = value, value
		}
	}
	for key, value := range r.Overrides {
		if _, known := c.values[key]; known {
			c.values[key], c.overrides[key] = value, value
		}
	}
	c.heartbeat = c.seconds("heartbeatInterval")
	c.pendingAvailability = r.Scheduled
	c.nextEventID = r.NextEventID
	restoreFacts(&c.sim, c.cfg.Model, s)
	for _, p := range r.Profiles {
		if p.Profile.Purpose == txProfile || (p.EVSE != 0 && c.sim.EVSEs[p.EVSE] == nil) {
			continue
		}
		if reason := c.checkProfile(p); reason != "" {
			return fmt.Errorf("could not restore OCPP 2.0.1 charging profile: %s", reason)
		}
		c.profiles = append(c.profiles, p)
	}
	c.rebuildProfiles()
	for _, event := range r.Events {
		event.Offline = true
		c.queueCall("TransactionEvent", &event)
	}
	for _, event := range r.Security {
		c.queueCall("SecurityEventNotification", &event)
	}
	for _, event := range r.FaultEvents {
		c.queueCall("NotifyEvent", &event)
	}
	now := s.SavedAt
	if now.IsZero() {
		now = time.Now()
	}
	for _, saved := range s.Connectors {
		if saved.Tx == nil {
			continue
		}
		c.nextRef = max(c.nextRef, saved.Tx.Ref)
		mc := c.cfg.Model.Connector(saved.NativeID(c.cfg.Model))
		tx, open := r.Transactions[saved.Tx.Ref]
		if !open && s.Adapter != nil && s.Adapter.Version == Protocol.Version {
			return fmt.Errorf("saved OCPP 2.0.1 transaction %d has no recovery record", saved.Tx.Ref)
		}
		if !open || mc == nil {
			continue
		}
		k := c.outlets[c.sim.Outlet(mc.Place())]
		k.Tx, k.tx = saved.Tx, &tx
		c.finish(k, now, "AbnormalCondition", "PowerLoss")
	}
	c.applyScheduled(now)
	return nil
}

func ReadProtocol(_ *model.Model, s *core.State) core.ProtocolReadings {
	r, _ := decodeRecovery(s)
	var result core.ProtocolReadings
	if s == nil {
		return result
	}
	result.Transactions = make(map[int]core.TransactionReading, len(r.Transactions))
	for _, k := range s.Connectors {
		if k.Tx == nil {
			continue
		}
		if tx, ok := r.Transactions[k.Tx.Ref]; ok {
			id, _ := json.Marshal(tx.ID)
			result.Transactions[k.Tx.Ref] = core.TransactionReading{ID: id, DisplayID: tx.ID}
		}
	}
	for range r.Events {
		result.Queued = append(result.Queued, core.QueuedReading{Action: "TransactionEvent"})
	}
	for _, installed := range r.Profiles {
		p := installed.Profile
		if p.validate() != "" {
			continue
		}
		schedule := p.Schedules[0]
		periods := make([]string, 0, len(schedule.Periods))
		for _, period := range schedule.Periods {
			periods = append(periods, fmt.Sprintf("%g %s from %ds", *period.Limit, schedule.Unit, *period.Start))
		}
		kind := p.Kind
		if p.Recurrency != "" {
			kind += " " + p.Recurrency
		}
		body, _ := json.Marshal(p)
		result.Profiles = append(result.Profiles, core.ProfileReading{
			Place: model.Place{EVSE: installed.EVSE}, Profile: body, ID: *p.ID,
			Purpose: p.Purpose, Kind: kind, Priority: *p.Stack, Periods: strings.Join(periods, ", "),
		})
	}
	return result
}

func (c *Charger) arrive() {
	d := c.cfg.Declared
	if d == nil {
		return
	}
	c.sim.ApplyDeclared(d, c.cfg.Model)
	now := time.Now()
	if fault := c.sim.Device.Fault; fault != nil && d.FaultDeclared {
		c.reportFault(model.Place{}, "ChargingStation", now, fault, nil)
	}
	for _, declared := range d.Connectors {
		if declared.Fault == nil {
			continue
		}
		place := declared.Place
		if mc := c.cfg.Model.Connector(declared.NativeID(c.cfg.Model)); mc != nil {
			place = mc.Place()
		}
		if declared.WholeEVSE {
			place.Connector = 0
		}
		name, _, err := c.faultTarget(place)
		if err == nil {
			c.reportFault(place, name, now, declared.Fault, nil)
		}
	}
	for _, k := range c.sim.Connectors {
		mc := c.cfg.Model.NativeConnector(k.Place)
		declared := d.AtConnector(c.cfg.Model, mc.ID)
		if declared != nil && declared.EV != nil {
			c.freshArrival(c.outlets[k], chargingFacts{state: "Idle"}, now)
		}
	}
}
