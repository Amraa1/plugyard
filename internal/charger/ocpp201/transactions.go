package ocpp201

import (
	"context"
	"crypto/rand"
	"strconv"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/ev"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

type outlet struct {
	*core.Connector
	token          *idToken
	waitUntil      time.Time
	remoteStart    *int
	autoAuth       *ev.EV
	remotePending  *remoteReservation
	pendingProfile *remoteProfile
	remoteWaiting  bool
	lastStatus     string
	tx             *transaction
	readyAt        time.Time
	offerPhases    int
}

type transaction struct {
	ID         string    `json:"id"`
	NextSeq    int       `json:"nextSeq"`
	NextMeter  time.Time `json:"-"`
	ReportedEV bool      `json:"reportedEV,omitempty"`
	StopReason string    `json:"stopReason,omitempty"`
}

type transactionInfo struct {
	ID            string `json:"transactionId"`
	ChargingState string `json:"chargingState,omitempty"`
	StoppedReason string `json:"stoppedReason,omitempty"`
	RemoteStartID *int   `json:"remoteStartId,omitempty"`
}

type evseAddress struct {
	ID        int `json:"id"`
	Connector int `json:"connectorId,omitempty"`
}

type transactionEvent struct {
	EventType string          `json:"eventType"`
	Timestamp time.Time       `json:"timestamp"`
	Trigger   string          `json:"triggerReason"`
	Seq       int             `json:"seqNo"`
	Offline   bool            `json:"offline,omitempty"`
	Info      transactionInfo `json:"transactionInfo"`
	EVSE      *evseAddress    `json:"evse,omitempty"`
	Token     *idToken        `json:"idToken,omitempty"`
	Samples   []meterValue    `json:"meterValue,omitempty"`
}

type chargingFacts struct {
	plugged    bool
	authorized bool
	delivering bool
	state      string
}

func facts(k *outlet) chargingFacts {
	f := chargingFacts{k.EV != nil, k.AcceptedTag, k.Delivering, "Idle"}
	switch {
	case k.Delivering:
		f.state = "Charging"
	case k.EV != nil && k.HeldByEV:
		f.state = "SuspendedEV"
	case k.EV != nil && k.HeldByEVSE:
		f.state = "SuspendedEVSE"
	case k.EV != nil:
		f.state = "EVConnected"
	}
	return f
}

var supportedPoints = []string{"EVConnected", "Authorized", "PowerPathClosed", "EnergyTransfer"}

func (f chargingFacts) includes(point string) bool {
	switch point {
	case "EVConnected":
		return f.plugged
	case "Authorized":
		return f.authorized
	case "PowerPathClosed":
		return f.plugged && f.authorized
	case "EnergyTransfer":
		return f.delivering
	}
	return false
}

func startsAt(points string, before, after chargingFacts) bool {
	for point := range strings.SplitSeq(points, ",") {
		point = strings.TrimSpace(point)
		if !before.includes(point) && after.includes(point) {
			return true
		}
	}
	return false
}

func stopsAt(points string, before, after chargingFacts) bool {
	for point := range strings.SplitSeq(points, ",") {
		point = strings.TrimSpace(point)
		if point == "PowerPathClosed" {
			if (before.plugged && !after.plugged) || (before.authorized && !after.authorized) {
				return true
			}
		} else if before.includes(point) && !after.includes(point) {
			return true
		}
	}
	return false
}

func (c *Charger) available(k *outlet) bool {
	return !c.sim.Device.Inoperative && !c.sim.Device.Fault.Stops() &&
		!k.Parent.Inoperative && !k.Inoperative && !k.ReportedFault().Stops()
}

func (c *Charger) admits(k *outlet) bool {
	return c.available(k) && !k.Updating && !c.scheduled(k) && !c.sim.SiblingInUse(k.Connector)
}

func (c *Charger) setToken(k *outlet, token *idToken, remoteID *int, now time.Time) {
	k.token, k.AcceptedTag, k.remoteStart = token, token != nil, remoteID
	k.remoteWaiting = remoteID != nil && k.EV == nil
	k.waitUntil = time.Time{}
	if token != nil && k.EV == nil {
		k.waitUntil = now.Add(c.seconds("connectionTimeout"))
	}
	if token == nil {
		k.CableLocked = false
		k.readyAt = time.Time{}
		k.pendingProfile = nil
	} else if k.Tx != nil {
		k.Tx.IDTag, k.Tx.TagType = token.ID, token.Type
		k.tx.StopReason = ""
	}
}

// An EVSE-scoped remote start can be waiting before the driver chooses a cable.
func (c *Charger) attachRemoteStart(k *outlet, now time.Time) {
	for _, other := range k.Parent.Connectors {
		pending := c.outlets[other]
		if pending == k || !pending.remoteWaiting {
			continue
		}
		k.token, k.AcceptedTag = pending.token, pending.AcceptedTag
		k.remoteStart, k.waitUntil = pending.remoteStart, pending.waitUntil
		k.pendingProfile = pending.pendingProfile
		k.tx, k.Tx = pending.tx, pending.Tx
		pending.tx, pending.Tx = nil, nil
		c.setToken(pending, nil, nil, now)
		return
	}
}

func (c *Charger) deauthorize(k *outlet, now time.Time, trigger, reason string) {
	c.advance(k, now)
	before, old := facts(k), k.token
	c.setToken(k, nil, nil, now)
	if k.EV == nil && k.tx != nil {
		c.end(k, now, trigger, reason, old)
	} else {
		c.transition(k, before, now, trigger, reason, old, true)
	}
	c.save(now)
}

func (c *Charger) transition(k *outlet, before chargingFacts, now time.Time, trigger, stop string, token *idToken, report bool) {
	c.changeCharging(k, before, now, trigger, stop, token, report)
	if before.delivering != k.Delivering && len(c.sim.Profiles) != 0 {
		c.refreshOffers(now)
	}
}

func (c *Charger) changeCharging(k *outlet, before chargingFacts, now time.Time, trigger, stop string, token *idToken, report bool) {
	if k.EV != nil && k.AcceptedTag && k.readyAt.IsZero() {
		k.readyAt = now
	}
	if k.EV == nil || !k.AcceptedTag {
		k.readyAt = time.Time{}
	}
	previousOffer := k.OfferedW
	offer, limit := c.offer(k, now)
	k.OfferedW, k.LimitW, k.offerPhases = offer.Watts, limit, offer.Phases
	k.HeldByEV = k.EV != nil && k.AcceptedTag && k.EV.Full()
	k.HeldByEVSE = k.EV != nil && k.AcceptedTag && (!c.available(k) || (k.Updating && k.Tx == nil) || k.OfferedW == 0)
	k.Delivering = k.EV != nil && k.AcceptedTag && !k.HeldByEV && !k.HeldByEVSE
	if k.Delivering {
		if !before.delivering {
			k.Advanced = now
		}
		k.PowerW = k.EV.PowerWithin(k.MaxPower, k.OfferedW)
	} else {
		k.PowerW = 0
	}
	after := facts(k)
	switch {
	case k.tx == nil && c.admits(k) && startsAt(c.values["txStartPoints"], before, after):
		c.nextRef++
		portable := &core.TxState{Ref: c.nextRef, StartedAt: now}
		if k.token != nil {
			portable.IDTag, portable.TagType = k.token.ID, k.token.Type
		}
		k.BeginTransaction(portable)
		k.tx = &transaction{ID: rand.Text(), NextMeter: now.Add(c.seconds("meterValueSampleInterval"))}
		c.bindRemoteProfile(k)
		if k.remoteStart != nil {
			trigger = "RemoteStart"
		}
		c.record(k, now, "Started", trigger, "", k.token)
	case k.tx != nil && stopsAt(c.values["txStopPoints"], before, after):
		c.setToken(k, nil, nil, now)
		c.end(k, now, trigger, stop, token)
	case k.tx != nil && (report || before.state != after.state || before.plugged != after.plugged):
		if stop != "" {
			k.tx.StopReason = stop
		}
		c.record(k, now, "Updated", trigger, "", token)
	case k.tx != nil && k.Delivering && c.significantRateChange(previousOffer, k.OfferedW):
		c.record(k, now, "Updated", "ChargingRateChanged", "", nil)
	}
	c.reportStatuses(now)
}

func (c *Charger) finish(k *outlet, now time.Time, trigger, stop string) {
	c.advance(k, now)
	token := k.token
	c.setToken(k, nil, nil, now)
	if k.tx != nil {
		c.end(k, now, trigger, stop, token)
	} else {
		k.Delivering, k.HeldByEV, k.HeldByEVSE, k.PowerW = false, false, false, 0
	}
}

func (c *Charger) end(k *outlet, now time.Time, trigger, stop string, token *idToken) {
	if stop == "" || (stop == "EVDisconnected" && k.tx.StopReason != "") {
		stop = k.tx.StopReason
	}
	if stop == "" {
		stop = "Other"
	}
	k.Delivering, k.HeldByEV, k.HeldByEVSE, k.PowerW = false, false, false, 0
	c.record(k, now, "Ended", trigger, stop, token)
	c.dropTransactionProfiles(k.tx.ID)
	k.tx = nil
	k.EndTransaction()
	c.applyScheduled(now)
}

func (c *Charger) record(k *outlet, now time.Time, kind, trigger, stop string, token *idToken) {
	tx := k.tx
	event := &transactionEvent{
		EventType: kind, Timestamp: now.UTC(), Trigger: trigger, Seq: tx.NextSeq,
		Offline: c.sim.Connection != core.Online || c.sim.NetworkDown,
		Info:    transactionInfo{ID: tx.ID, ChargingState: facts(k).state, StoppedReason: stop, RemoteStartID: k.remoteStart},
		Token:   token,
	}
	if !tx.ReportedEV || kind == "Started" {
		connector := 0
		if k.EV != nil {
			connector = k.Place.Connector
			tx.ReportedEV = true
		}
		event.EVSE = &evseAddress{ID: k.EVSE, Connector: connector}
	}
	switch {
	case kind == "Started":
		event.Samples = c.sample(k, now, "Transaction.Begin", c.values["startMeterValues"])
	case kind == "Ended":
		event.Samples = c.sample(k, now, "Transaction.End", c.values["stopMeterValues"])
	case trigger == "MeterValuePeriodic" || trigger == "ChargingRateChanged":
		event.Samples = c.sample(k, now, "Sample.Periodic", c.values["meterValues"])
	case trigger == "MeterValueClock":
		event.Samples = c.sample(k, now, "Sample.Clock", c.values["alignedMeterValues"])
	case trigger == "Trigger":
		event.Samples = c.sample(k, now, "Trigger", c.values["meterValues"])
	}
	k.remoteStart = nil
	tx.NextSeq++
	c.queueCall("TransactionEvent", event)
}

func (c *Charger) simulate(ctx context.Context) {
	ticker := time.NewTicker(c.cfg.Timing.Tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.mu.Lock()
			c.tick(time.Now())
			c.mu.Unlock()
		}
	}
}

func (c *Charger) tick(now time.Time) {
	c.stepFirmware(now)
	c.stepLog(now)
	for _, connector := range c.sim.Connectors {
		c.advance(c.outlets[connector], now)
	}
	offerChanged := false
	for _, connector := range c.sim.Connectors {
		k := c.outlets[connector]
		switch {
		case !k.waitUntil.IsZero() && !now.Before(k.waitUntil) && k.EV == nil:
			c.deauthorize(k, now, "EVConnectTimeout", "Timeout")
		case k.Delivering && k.EV != nil && k.EV.Full():
			if c.cfg.Model.OnEvFull == model.OnEvFullSuspend {
				c.transition(k, facts(k), now, "ChargingStateChanged", "StoppedByEV", nil, false)
				c.save(now)
			} else {
				c.deauthorize(k, now, "ChargingStateChanged", "StoppedByEV")
			}
		}
		if len(c.sim.Profiles) != 0 || k.pendingProfile != nil || k.LimitW != core.NoLimit {
			offerChanged = c.refreshOffer(k, now) || offerChanged
		}
		if k.tx != nil && c.seconds("meterValueSampleInterval") > 0 && !now.Before(k.tx.NextMeter) {
			k.tx.NextMeter = now.Add(c.seconds("meterValueSampleInterval"))
			c.record(k, now, "Updated", "MeterValuePeriodic", "", nil)
			c.save(now)
		}
		before := facts(k)
		switch c.sim.Renew(connector, now) {
		case core.EVArrived:
			c.freshArrival(k, before, now)
			c.save(now)
		case core.EVDeparted:
			k.CableLocked = false
			c.transition(k, before, now, "EVCommunicationLost", "EVDisconnected", nil, false)
			c.save(now)
		}
	}
	c.aligned(now)
	for evse := range c.resets {
		if !c.busy(model.Place{EVSE: evse}) {
			delete(c.resets, evse)
			c.reset(evse, "RemoteReset")
		}
	}
	if offerChanged || (!c.nextSave.IsZero() && !now.Before(c.nextSave)) {
		c.save(now)
	}
}

func (c *Charger) advance(k *outlet, now time.Time) {
	c.sim.AdvanceOffered(k.Connector, now)
}

func (c *Charger) seconds(setting string) time.Duration {
	n, _ := strconv.Atoi(c.values[setting])
	return secondsOr(n, 0)
}

func (c *Charger) freshArrival(k *outlet, before chargingFacts, now time.Time) {
	k.CableLocked = true
	c.authorizeOnPlug(k, now)
	trigger := "CablePluggedIn"
	if k.remoteStart != nil {
		trigger = "RemoteStart"
	}
	var token *idToken
	if !before.authorized {
		token = k.token
	}
	c.transition(k, before, now, trigger, "", token, false)
}

func (c *Charger) authorizeOnPlug(k *outlet, now time.Time) {
	if c.cfg.Model.StartOn != model.StartOnPlug || k.EV == nil || k.token != nil || !c.admits(k) || c.hasRemoteReservation(k) {
		return
	}
	if c.cfg.Model.StartTag == "" {
		c.setToken(k, &idToken{Type: "NoAuthorization"}, nil, now)
	} else {
		k.autoAuth = k.EV
		signal(c.wake)
	}
}
