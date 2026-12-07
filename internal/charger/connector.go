package charger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

// connector is the state of one connector. It is guarded by Charger.mu.
type connector struct {
	id int
	model.Place
	maxPower float64 // W

	// status and code are the status and error code last reported to the
	// CSMS.
	status string
	code   string
	// fault is the fault the connector has, or nil.
	fault     *Fault
	evseFault *Fault
	// inoperative says the CSMS has made the connector unavailable. scheduled
	// says it is to become so when its transaction ends.
	inoperative bool
	scheduled   bool
	// updating says the charger keeps the connector free for a firmware
	// installation.
	updating bool
	// meterWh is the meter register. It only counts up and is not reset
	// between transactions.
	meterWh float64
	// powerW is the power the EV drew the last time it was advanced.
	powerW float64
	// advanced is the moment up to which the EV's charging has been
	// accounted for.
	advanced time.Time
	// limitW is the limit charging profiles put on the transaction, or
	// noLimit. offeredW is what the connector offers the EV under it, and
	// suspended says that this is nothing.
	limitW    float64
	offeredW  float64
	suspended bool

	ev *ev.EV // nil when nothing is plugged in
	tx *transaction
	// pending is a tag that was accepted before an EV was plugged in.
	pending *pendingTag
	// finishing is set when a transaction has ended and the EV is still
	// plugged in.
	finishing bool
	// renewal keeps the connector's declared EV renewed, or is nil. It ends
	// when an EV is plugged in or unplugged by hand.
	renewal *renewal
}

type transaction struct {
	// ref identifies the transaction inside the charger. Messages queued
	// before the CSMS has given the transaction an ID carry it instead.
	ref int
	// id is the transaction ID given by the CSMS. It is zero until the CSMS
	// has answered StartTransaction; confirmed is closed at that point.
	id        int
	confirmed chan struct{}

	idTag       string
	tagType     string
	parentIDTag string
	// started is when the transaction started. Relative charging schedules
	// count from it.
	started time.Time

	// begin is the reading taken when the transaction started, for the
	// transactionData of StopTransaction.
	begin *v16.MeterValue
	// evFull is set when the EV has reached its target and the transaction
	// was left open.
	evFull     bool
	nextSample time.Time
}

type pendingTag struct {
	tag     string
	tagType string
	parent  string
	// profile is the TxProfile a RemoteStartTransaction gave for the
	// transaction, or nil.
	profile *v16.ChargingProfile
	timer   *time.Timer
}

// ConnectorOCPP is the OCPP 1.6 view of a physical connector.
type ConnectorOCPP struct {
	ConnectorID int    `json:"connectorId"`
	Status      string `json:"status,omitempty"`
	ErrorCode   string `json:"errorCode,omitempty"`
}

// Snapshot is the state of a charger at one moment.
type Snapshot struct {
	ChargePointID string              `json:"chargePointId"`
	Connection    string              `json:"state"`
	Fault         *Fault              `json:"fault,omitempty"`
	Unavailable   bool                `json:"unavailable,omitempty"`
	OCPP          ChargerOCPP         `json:"ocpp"`
	Connectors    []ConnectorSnapshot `json:"connectors"`
	// MessagesSent and MessagesReceived count the OCPP messages since the
	// charger was powered on.
	MessagesSent     int64 `json:"messagesSent"`
	MessagesReceived int64 `json:"messagesReceived"`
}

// ChargerOCPP is the charger-wide information supplied by the adapter.
type ChargerOCPP struct {
	Version    string `json:"version"`
	BootStatus string `json:"bootStatus,omitempty"`
}

// ConnectorSnapshot is the state of a connector at one moment.
type ConnectorSnapshot struct {
	model.Place
	OCPP               ConnectorOCPP `json:"ocpp"`
	State              string        `json:"state"`
	CablePlugged       bool          `json:"cablePlugged,omitempty"`
	TagAccepted        bool          `json:"tagAccepted,omitempty"`
	TransactionRunning bool          `json:"transactionRunning,omitempty"`
	Fault              *Fault        `json:"fault,omitempty"`
	// TransactionID is zero when there is no transaction, or when the CSMS
	// has not confirmed it yet.
	TransactionID int     `json:"transactionId,omitempty"`
	PowerW        float64 `json:"powerW"`
	MeterWh       float64 `json:"meterWh"`
	// SoC is the EV's state of charge from 0 to 1, or nil with no EV.
	SoC *float64 `json:"soc,omitempty"`
}

// At selects a connector reading using the same addressing as actions.
func (s Snapshot) At(evse, connector int) (ConnectorSnapshot, error) {
	if evse == 0 && connector == 0 {
		if len(s.Connectors) == 0 || s.Connectors[0].EVSE != s.Connectors[len(s.Connectors)-1].EVSE {
			return ConnectorSnapshot{}, errors.New("name an EVSE or connector")
		}
		evse = s.Connectors[0].EVSE
	}
	var selected ConnectorSnapshot
	for _, k := range s.Connectors {
		switch {
		case evse == 0 && k.OCPP.ConnectorID == connector:
			return k, nil
		case evse == 0 || k.EVSE != evse:
			continue
		case connector != 0 && k.Connector == connector:
			return k, nil
		case connector == 0:
			if k.CablePlugged || k.TagAccepted || k.TransactionRunning {
				return k, nil
			}
			if selected.EVSE == 0 {
				selected = k
			}
		}
	}
	if selected.EVSE != 0 {
		return selected, nil
	}
	if evse == 0 {
		return selected, fmt.Errorf("no connector %d", connector)
	}
	if connector == 0 {
		return selected, fmt.Errorf("no EVSE %d", evse)
	}
	return selected, fmt.Errorf("no connector %d on EVSE %d", connector, evse)
}

// Snapshot returns the charger's current state.
func (c *Charger) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	s := Snapshot{
		ChargePointID: c.cfg.ID,
		Connection:    c.connection,
		Fault:         c.zero.fault, Unavailable: c.zero.inoperative,
		OCPP:             ChargerOCPP{Version: c.cfg.Model.OCPPVersion(), BootStatus: c.bootStatus},
		Connectors:       make([]ConnectorSnapshot, 0, len(c.connectors)),
		MessagesSent:     c.sent.Load(),
		MessagesReceived: c.received.Load(),
	}
	now := time.Now()
	for _, k := range c.connectors {
		// Bring the reading up to this moment, not the last tick.
		c.advance(k, now)
		ks := ConnectorSnapshot{
			Place:        k.Place,
			OCPP:         ConnectorOCPP{ConnectorID: k.id, Status: k.status},
			State:        k.currentState(),
			CablePlugged: k.ev != nil, TagAccepted: k.pending != nil || k.tx != nil, TransactionRunning: k.tx != nil,
			Fault:   k.reportedFault(),
			PowerW:  math.Round(k.powerW),
			MeterWh: math.Floor(k.meterWh),
		}
		if ks.Fault != nil {
			ks.OCPP.ErrorCode = ks.Fault.OCPPCode()
		}
		if k.tx != nil {
			ks.TransactionID = k.tx.id
		}
		if k.ev != nil {
			soc := math.Round(k.ev.SoC()*1000) / 1000
			ks.SoC = &soc
		}
		s.Connectors = append(s.Connectors, ks)
	}
	return s
}

func (c *Charger) connector(id int) (*connector, error) {
	for _, k := range c.connectors {
		if k.id == id {
			return k, nil
		}
	}
	return nil, fmt.Errorf("the charger has no connector %d", id)
}

// EVSEStates lists the states derived from the charger's physical facts.
var EVSEStates = []string{"idle", "authorized", "plugged", "started", "charging", "suspended-ev", "suspended-evse", "finished", "faulted", "unavailable"}

// currentState reads the EVSE state from the connector's facts.
func (k *connector) currentState() string {
	switch {
	case k.reportedFault().Stops():
		return "faulted"
	case k.tx != nil && k.tx.evFull:
		return "suspended-ev"
	case k.tx != nil && k.suspended:
		return "suspended-evse"
	case k.tx != nil:
		return "charging"
	case k.inoperative || k.updating:
		return "unavailable"
	case k.ev != nil && k.finishing:
		return "finished"
	case k.ev != nil:
		return "plugged"
	case k.pending != nil:
		return "authorized"
	default:
		return "idle"
	}
}

// A stopping fault takes precedence if both the connector and its EVSE
// have faults. Otherwise show the narrower fault first.
func (k *connector) reportedFault() *Fault {
	if k.fault.Stops() || (k.fault != nil && !k.evseFault.Stops()) {
		return k.fault
	}
	return k.evseFault
}

// currentStatus works out the OCPP status of a connector from its state.
func (k *connector) currentStatus() string {
	switch k.currentState() {
	case "faulted":
		return v16.StatusFaulted
	case "suspended-ev":
		return v16.StatusSuspendedEV
	case "suspended-evse":
		return v16.StatusSuspendedEVSE
	case "charging":
		return v16.StatusCharging
	case "unavailable":
		return v16.StatusUnavailable
	case "finished":
		return v16.StatusFinishing
	case "plugged", "authorized":
		return v16.StatusPreparing
	default:
		return v16.StatusAvailable
	}
}

// reportStatus tells the CSMS when a connector's status has changed. The
// caller holds c.mu.
func (c *Charger) reportStatus(k *connector) {
	status, code := k.currentStatus(), k.errorCode()
	if status == k.status && code == k.code {
		return
	}
	k.status, k.code = status, code
	switch {
	case k.id == 0:
		c.event("the charger is %s%s", status, faultSuffix(code))
	default:
		c.event("connector %d is %s%s", k.id, status, faultSuffix(code))
	}
	// While offline nothing is queued: every connector's status is reported
	// afresh when the charger is back online.
	if c.conn != nil {
		c.enqueueStatus(k)
	}
}

// enqueueStatus queues a StatusNotification with the connector's status as
// it is now. The caller holds c.mu.
func (c *Charger) enqueueStatus(k *connector) {
	now := v16.Time{Time: time.Now()}
	req := &v16.StatusNotificationRequest{
		ConnectorID: k.id,
		ErrorCode:   k.code,
		Status:      k.status,
		Timestamp:   &now,
	}
	if fault := k.reportedFault(); fault != nil {
		req.Info = fault.Info
		req.VendorErrorCode = fault.VendorCode
	}
	c.enqueue(&outMsg{action: v16.ActionStatusNotification, req: req, volatile: true})
}

// errorCode returns the error code the connector reports.
func (k *connector) errorCode() string {
	if fault := k.reportedFault(); fault != nil {
		return fault.OCPPCode()
	}
	return v16.ErrorCodeNoError
}

func faultSuffix(code string) string {
	if code == v16.ErrorCodeNoError {
		return ""
	}
	return " (" + code + ")"
}

// ResolvePlace resolves a native connector or a core EVSE and connector.
func (c *Charger) ResolvePlace(evse, native int, whole bool) (model.Place, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if evse == 0 && native != 0 {
		k, err := c.connector(native)
		if err != nil {
			return model.Place{}, 0, err
		}
		return k.Place, k.id, nil
	}
	if evse == 0 {
		if whole {
			return model.Place{}, 0, nil
		}
		if len(c.connectors) == 0 || c.connectors[0].EVSE != c.connectors[len(c.connectors)-1].EVSE {
			return model.Place{}, 0, errors.New("name an EVSE or connector on this charger")
		}
		evse = c.connectors[0].EVSE
	}
	var selected *connector
	for _, k := range c.connectors {
		if k.EVSE != evse {
			continue
		}
		if native != 0 {
			if k.Connector == native {
				return k.Place, k.id, nil
			}
			continue
		}
		if selected == nil {
			selected = k
		}
		if k.ev != nil || k.pending != nil || k.tx != nil {
			selected = k
			break
		}
	}
	if selected != nil {
		return selected.Place, selected.id, nil
	}
	if native != 0 {
		return model.Place{}, 0, fmt.Errorf("EVSE %d has no connector %d", evse, native)
	}
	return model.Place{}, 0, fmt.Errorf("the charger has no EVSE %d", evse)
}

func (c *Charger) siblingInUse(k *connector) bool {
	for _, other := range c.connectors {
		if other != k && other.EVSE == k.EVSE && (other.ev != nil || other.pending != nil || other.tx != nil) {
			return true
		}
	}
	return false
}

// blocked says why no transaction can start on a connector, or returns "".
// The caller holds c.mu.
func (c *Charger) blocked(k *connector) string {
	switch {
	case c.siblingInUse(k):
		return "another connector of this EVSE is already in use"
	case c.zero.fault.Stops():
		return "the charger has a fault (" + c.zero.fault.OCPPCode() + "); clear it first"
	case k.reportedFault().Stops():
		return "the connector has a fault (" + k.reportedFault().OCPPCode() + "); clear it first"
	case k.inoperative:
		return "the CSMS has made the connector unavailable"
	case k.updating:
		return "the charger is installing firmware"
	}
	return ""
}

// Plug plugs an EV into a connector. It returns a description of what
// happened, or an error if the action could not be carried out.
func (c *Charger) Plug(ctx context.Context, connectorID int, params ev.Params) (string, error) {
	if err := params.Validate(); err != nil {
		return "", err
	}

	c.mu.Lock()
	if c.off {
		c.mu.Unlock()
		return "", errOff
	}
	k, err := c.connector(connectorID)
	if err != nil {
		c.mu.Unlock()
		return "", err
	}
	if k.ev != nil {
		c.mu.Unlock()
		return "", errors.New("the connector already has an EV")
	}
	if c.siblingInUse(k) {
		c.mu.Unlock()
		return "", errors.New("another connector of this EVSE is already in use")
	}

	k.ev = ev.New(params)
	k.finishing = false
	// An EV plugged in by hand is not renewed, and takes the place of a
	// fresh one that was on its way.
	k.renewal = nil
	c.dirty = true
	outcome := fmt.Sprintf("EV plugged in (%s kWh, %.0f%%)",
		strconv.FormatFloat(params.BatteryWh/1000, 'f', -1, 64), params.SoC*100)
	c.event("connector %d: %s", k.id, outcome)

	var tx *transaction
	switch {
	case k.pending != nil:
		// A tag was accepted before the EV arrived.
		p := k.pending
		p.timer.Stop()
		k.pending = nil
		tx = c.startTx(k, p.tag, p.parent, p.tagType)
		c.installTx(k, p.profile)
	case c.cfg.Model.StartOn == model.StartOnPlug && c.blocked(k) == "":
		tx = c.startTx(k, c.cfg.Model.StartTag, "", model.DefaultTagType)
	}
	c.reportStatus(k)
	c.unlock()

	if tx != nil {
		outcome += ", " + c.awaitStart(ctx, k, tx)
	}
	return outcome, nil
}

// Unplug removes the EV from a connector, ending its transaction if there
// is one.
func (c *Charger) Unplug(connectorID int) (string, error) {
	c.mu.Lock()
	defer c.unlock()

	if c.off {
		return "", errOff
	}
	k, err := c.connector(connectorID)
	if err != nil {
		return "", err
	}
	if k.ev == nil {
		return "", errors.New("the connector has no EV")
	}
	c.dirty = true

	outcome := "EV unplugged"
	if k.tx != nil {
		outcome += ", " + c.stopTx(k, v16.ReasonEVDisconnected, k.tx.idTag)
	}
	k.ev = nil
	k.finishing = false
	// Unplugged by hand, the declared EV is not renewed.
	k.renewal = nil
	c.event("connector %d: EV unplugged", k.id)
	c.reportStatus(k)
	return outcome, nil
}

// StopTransaction ends a transaction while leaving the cable connected.
func (c *Charger) StopTransaction(connectorID int) (string, error) {
	c.mu.Lock()
	defer c.unlock()
	if c.off {
		return "", errOff
	}
	k, err := c.connector(connectorID)
	if err != nil {
		return "", err
	}
	if k.tx == nil {
		return "", errors.New("the connector has no transaction")
	}
	outcome := c.stopTx(k, v16.ReasonLocal, k.tx.idTag)
	c.reportStatus(k)
	return outcome, nil
}

// Unlock releases the cable at the named connector.
func (c *Charger) Unlock(connectorID int) (string, error) {
	c.mu.Lock()
	defer c.unlock()
	if c.off {
		return "", errOff
	}
	k, err := c.connector(connectorID)
	if err != nil {
		return "", err
	}
	return c.unlockCable(k), nil
}

func (c *Charger) unlockCable(k *connector) string {
	outcome := "connector unlocked"
	if k.tx != nil {
		outcome += ", " + c.stopTx(k, v16.ReasonUnlockCommand, k.tx.idTag)
		c.reportStatus(k)
	}
	return outcome
}

// Tap presents a tag at a connector: it stops the connector's transaction if
// the tag is entitled to, and otherwise asks the CSMS to authorize the tag
// and starts a transaction. A tag the CSMS rejects is an outcome, not an
// error.
func (c *Charger) Tap(ctx context.Context, connectorID int, tag string) (string, error) {
	return c.TapTag(ctx, connectorID, tag, "")
}

// TapTag presents a typed tag. OCPP 1.6 carries its identifier only.
func (c *Charger) TapTag(ctx context.Context, connectorID int, tag, tagType string) (string, error) {
	tagType, err := model.TagType(tagType)
	if err != nil {
		return "", err
	}
	tag = strings.TrimSpace(tag)
	switch {
	case tag == "":
		return "", errors.New("the tag is empty")
	case len(tag) > 20:
		return "", errors.New("the tag is longer than the 20 characters OCPP 1.6 allows")
	}

	c.mu.Lock()
	if c.off {
		c.mu.Unlock()
		return "", errOff
	}
	k, err := c.connector(connectorID)
	if err != nil {
		c.mu.Unlock()
		return "", err
	}
	running := k.tx
	switch {
	case running != nil && running.idTag == tag:
		// The tag that started the transaction stops it, with no need to
		// ask the CSMS.
		outcome := c.stopTx(k, v16.ReasonLocal, tag)
		c.reportStatus(k)
		c.unlock()
		return outcome, nil
	case running == nil && c.blocked(k) != "":
		reason := c.blocked(k)
		c.mu.Unlock()
		return "", errors.New(reason)
	case running == nil && k.pending != nil:
		c.mu.Unlock()
		return "", errors.New("a tag has already been accepted and the connector is waiting for an EV")
	}
	c.mu.Unlock()

	info, err := c.authorize(ctx, tag)
	if err != nil {
		return "", err
	}

	c.mu.Lock()
	// The connector may have changed while the CSMS was answering.
	if k.tx != running || (running == nil && (k.pending != nil || c.blocked(k) != "")) {
		c.mu.Unlock()
		return "", errors.New("the connector changed state while the tag was being authorized")
	}

	if running != nil {
		defer c.unlock()
		if info.Status != v16.AuthorizationAccepted {
			return fmt.Sprintf("tag rejected by the CSMS (%s), transaction continues", info.Status), nil
		}
		if info.ParentIDTag == "" || info.ParentIDTag != running.parentIDTag {
			c.event("connector %d: tag %s is not entitled to stop the transaction", k.id, tag)
			return "tag is not the one that started the transaction and does not share its parent, transaction continues", nil
		}
		outcome := c.stopTx(k, v16.ReasonLocal, tag)
		c.reportStatus(k)
		return outcome, nil
	}

	if info.Status != v16.AuthorizationAccepted {
		c.mu.Unlock()
		c.event("connector %d: tag %s rejected by the CSMS (%s)", k.id, tag, info.Status)
		return fmt.Sprintf("tag rejected by the CSMS (%s)", info.Status), nil
	}

	outcome, tx := c.admit(k, tag, info.ParentIDTag, tagType, nil)
	c.reportStatus(k)
	c.unlock()
	if tx != nil {
		outcome = c.awaitStart(ctx, k, tx)
	}
	return "tag accepted, " + outcome, nil
}

// admit acts on a tag that may charge on a connector: it starts a
// transaction if an EV is plugged in, and otherwise has the connector wait
// for one. profile is the TxProfile a remote start gave for the transaction,
// or nil. The caller holds c.mu and reports the connector's status
// afterwards; admit itself reports only the Preparing that a Finishing
// connector passes through.
func (c *Charger) admit(k *connector, tag, parent, tagType string, profile *v16.ChargingProfile) (string, *transaction) {
	if k.ev != nil {
		if k.finishing {
			// The EV stayed plugged in after its last transaction. OCPP 1.6
			// has no step from Finishing to Charging, so the connector
			// reports Preparing on the way.
			k.finishing = false
			c.reportStatus(k)
		}
		tx := c.startTx(k, tag, parent, tagType)
		c.installTx(k, profile)
		return "", tx
	}

	timeout := c.configSeconds("ConnectionTimeOut")
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	p := &pendingTag{tag: tag, parent: parent, tagType: tagType, profile: profile}
	p.timer = time.AfterFunc(timeout, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if k.pending == p {
			k.pending = nil
			c.event("connector %d: no EV was plugged in within %s, tag forgotten", k.id, timeout)
			c.reportStatus(k)
		}
	})
	k.pending = p
	c.event("connector %d: tag %s accepted, waiting for an EV", k.id, tag)
	return fmt.Sprintf("waiting %s for an EV", timeout), nil
}

// authorize finds out whether a tag may charge: from the CSMS when the
// charger is online, and otherwise from what the configuration allows a
// charger to decide by itself.
func (c *Charger) authorize(ctx context.Context, tag string) (v16.IDTagInfo, error) {
	c.mu.Lock()
	conn := c.conn
	if conn == nil {
		defer c.mu.Unlock()
		if info, ok := c.authCache[tag]; ok && c.configBool("AuthorizationCacheEnabled") && c.configBool("LocalAuthorizeOffline") {
			expired := info.ExpiryDate != nil && info.ExpiryDate.Before(time.Now())
			if info.Status == v16.AuthorizationAccepted && !expired {
				c.event("tag %s accepted from the authorization cache while offline", tag)
				return info, nil
			}
		}
		if c.configBool("AllowOfflineTxForUnknownId") {
			c.event("tag %s accepted while offline, as AllowOfflineTxForUnknownId allows", tag)
			return v16.IDTagInfo{Status: v16.AuthorizationAccepted}, nil
		}
		return v16.IDTagInfo{}, errors.New("the charger is offline, so the tag cannot be authorized")
	}
	c.mu.Unlock()

	var resp v16.AuthorizeResponse
	if err := c.call(ctx, conn, v16.ActionAuthorize, v16.AuthorizeRequest{IDTag: tag}, &resp); err != nil {
		return v16.IDTagInfo{}, fmt.Errorf("the CSMS did not answer Authorize: %w", err)
	}
	c.mu.Lock()
	c.remember(tag, resp.IDTagInfo)
	c.unlock()
	return resp.IDTagInfo, nil
}

// remember keeps what the CSMS said about a tag, if the authorization cache
// is on. The caller holds c.mu.
func (c *Charger) remember(tag string, info v16.IDTagInfo) {
	if tag == "" || info.Status == "" || !c.configBool("AuthorizationCacheEnabled") {
		return
	}
	c.authCache[tag] = info
	c.dirty = true
}

// startTx starts a transaction on a connector. The caller holds c.mu.
func (c *Charger) startTx(k *connector, tag, parent, tagType string) *transaction {
	now := time.Now()
	c.nextTxRef++
	tx := &transaction{
		ref:         c.nextTxRef,
		confirmed:   make(chan struct{}),
		idTag:       tag,
		tagType:     tagType,
		parentIDTag: parent,
		started:     now,
		begin:       c.sample(k, c.configMeasurands("StopTxnSampledData"), v16.ContextTransactionBegin, now),
	}
	if interval := c.configSeconds("MeterValueSampleInterval"); interval > 0 {
		tx.nextSample = now.Add(interval)
	}
	k.tx = tx
	k.finishing = false
	k.advanced = now

	c.unconfirmed[tx.ref] = tx
	c.enqueue(&outMsg{
		action: v16.ActionStartTransaction,
		req: &v16.StartTransactionRequest{
			ConnectorID: k.id,
			IDTag:       tag,
			MeterStart:  int(k.meterWh),
			Timestamp:   v16.Time{Time: now},
		},
		txRef: tx.ref,
	})
	c.event("connector %d: transaction started with tag %s", k.id, tag)
	c.applyLimit(k, now)
	return tx
}

// startAnswered takes in the CSMS's answer to a StartTransaction, or nil if
// it answered with an error. The caller holds c.mu.
func (c *Charger) startAnswered(m *outMsg, result json.RawMessage) {
	tx := c.unconfirmed[m.txRef]
	delete(c.unconfirmed, m.txRef)
	if tx != nil {
		defer close(tx.confirmed)
	}

	var resp v16.StartTransactionResponse
	if result == nil || json.Unmarshal(result, &resp) != nil {
		return
	}

	// Messages queued while the ID was unknown get it now.
	for _, queued := range c.outbox {
		if queued.txRef != m.txRef {
			continue
		}
		queued.txRef = 0
		switch req := queued.req.(type) {
		case *v16.StopTransactionRequest:
			req.TransactionID = resp.TransactionID
		case *v16.MeterValuesRequest:
			id := resp.TransactionID
			req.TransactionID = &id
		}
	}

	if tx == nil {
		// The transaction is from before a power loss and is already over.
		return
	}
	tx.id = resp.TransactionID
	c.remember(tx.idTag, resp.IDTagInfo)
	if resp.IDTagInfo.ParentIDTag != "" {
		tx.parentIDTag = resp.IDTagInfo.ParentIDTag
	}

	var k *connector
	for _, candidate := range c.connectors {
		if candidate.tx == tx {
			k = candidate
		}
	}
	if k == nil {
		return
	}
	c.event("connector %d: the CSMS confirmed transaction %d", k.id, tx.id)

	rejected := resp.IDTagInfo.Status != v16.AuthorizationAccepted
	if rejected && c.config["StopTransactionOnInvalidId"] != "false" {
		c.event("connector %d: the CSMS rejected tag %s at StartTransaction (%s)", k.id, tx.idTag, resp.IDTagInfo.Status)
		c.stopTx(k, v16.ReasonDeAuthorized, tx.idTag)
		c.reportStatus(k)
	}
}

// stopTx ends the connector's transaction and returns a description of what
// happened. The caller holds c.mu.
func (c *Charger) stopTx(k *connector, reason, tag string) string {
	tx := k.tx
	now := time.Now()
	// Count the energy delivered since the last tick, so that the final
	// reading is exact.
	c.advance(k, now)

	var data []v16.MeterValue
	if tx.begin != nil {
		data = append(data, *tx.begin)
		if end := c.sample(k, c.configMeasurands("StopTxnSampledData"), v16.ContextTransactionEnd, now); end != nil {
			data = append(data, *end)
		}
	}

	k.tx = nil
	k.powerW = 0
	k.finishing = k.ev != nil
	// A TxProfile ends with its transaction.
	c.dropTxProfiles(k.id)
	c.applyLimit(k, now)
	if k.scheduled {
		// The CSMS made the connector unavailable during the transaction.
		k.scheduled = false
		k.inoperative = true
	}

	m := &outMsg{
		action: v16.ActionStopTransaction,
		req: &v16.StopTransactionRequest{
			IDTag:           tag,
			MeterStop:       int(k.meterWh),
			Timestamp:       v16.Time{Time: now},
			TransactionID:   tx.id,
			Reason:          reason,
			TransactionData: data,
		},
	}
	// The CSMS may not have answered StartTransaction yet: the ID is then
	// filled in when it does.
	if tx.id == 0 && c.startPending(tx.ref) {
		m.txRef = tx.ref
	}
	c.enqueue(m)

	if tx.id != 0 {
		c.event("connector %d: transaction %d stopped (%s)", k.id, tx.id, reason)
		return fmt.Sprintf("transaction %d stopped", tx.id)
	}
	c.event("connector %d: transaction stopped (%s)", k.id, reason)
	return "transaction stopped"
}

// awaitStart waits a short while for the CSMS to confirm a transaction that
// was just started, so that the outcome can name it.
func (c *Charger) awaitStart(ctx context.Context, k *connector, tx *transaction) string {
	timer := time.NewTimer(c.cfg.Timing.CallTimeout)
	defer timer.Stop()
	select {
	case <-tx.confirmed:
	case <-ctx.Done():
	case <-timer.C:
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case tx.id == 0:
		return "transaction started, not yet confirmed by the CSMS"
	case k.tx != tx:
		return fmt.Sprintf("transaction %d started, then stopped", tx.id)
	default:
		return fmt.Sprintf("transaction %d started", tx.id)
	}
}

// simulate advances the EVs until ctx ends.
func (c *Charger) simulate(ctx context.Context) {
	ticker := time.NewTicker(c.cfg.Timing.Tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			c.tick(now)
		}
	}
}

// advance accounts for the EV's charging on a connector up to now. The
// caller holds c.mu.
func (c *Charger) advance(k *connector, now time.Time) {
	elapsed := now.Sub(k.advanced)
	k.advanced = now
	c.applyLimit(k, now)
	if k.tx == nil || k.ev == nil || k.tx.evFull {
		return
	}

	// Only charging runs faster with --speed; protocol timers such as the
	// sample interval stay in real time.
	simulated := time.Duration(float64(elapsed) * c.cfg.Speed)
	if simulated <= 0 {
		return
	}
	energy := k.ev.ChargeWithin(k.maxPower, k.offeredW, simulated)
	k.meterWh += energy
	k.powerW = energy / simulated.Hours()
}

// tick advances every connector to now, and acts on what that brings: an EV
// reaching its target, or a meter sample falling due.
func (c *Charger) tick(now time.Time) {
	c.mu.Lock()
	defer c.unlock()
	if c.off || c.killed {
		return
	}
	c.stepTransfers(now)

	for _, k := range c.connectors {
		c.renew(k, now)
		tx := k.tx
		if tx == nil || k.ev == nil {
			continue
		}
		c.advance(k, now)
		// Meter readings are saved every MeterSaveInterval seconds.
		if !now.Before(c.nextSave) {
			c.dirty = true
		}

		if !tx.evFull && k.ev.Full() {
			k.powerW = 0
			c.event("connector %d: the EV reached its target", k.id)
			if c.cfg.Model.OnEvFull == model.OnEvFullSuspend {
				tx.evFull = true
				c.dirty = true
			} else {
				c.stopTx(k, v16.ReasonOther, tx.idTag)
			}
		}

		if k.tx == tx && !tx.nextSample.IsZero() && !now.Before(tx.nextSample) {
			tx.nextSample = time.Time{}
			if interval := c.configSeconds("MeterValueSampleInterval"); interval > 0 {
				tx.nextSample = now.Add(interval)
			}
			c.enqueueMeterValues(k, tx, now, v16.ContextSamplePeriodic)
		}
		c.reportStatus(k)
	}
}

// enqueueMeterValues queues a MeterValues message. tx is nil when the
// connector has no transaction. The caller holds
// c.mu.
func (c *Charger) enqueueMeterValues(k *connector, tx *transaction, now time.Time, readingContext string) {
	value := c.sample(k, c.configMeasurands("MeterValuesSampledData"), readingContext, now)
	if value == nil {
		return
	}
	req := &v16.MeterValuesRequest{ConnectorID: k.id, MeterValue: []v16.MeterValue{*value}}
	m := &outMsg{action: v16.ActionMeterValues, req: req}
	switch {
	case tx == nil:
	case tx.id != 0:
		id := tx.id
		req.TransactionID = &id
	case c.startPending(tx.ref):
		m.txRef = tx.ref
	}
	c.enqueue(m)
}

// sample reads the given measurands from a connector. It returns nil when
// there is nothing to report. The caller holds c.mu.
func (c *Charger) sample(k *connector, measurands []string, readingContext string, now time.Time) *v16.MeterValue {
	var values []v16.SampledValue
	for _, measurand := range measurands {
		switch measurand {
		case v16.MeasurandEnergy:
			values = append(values, v16.SampledValue{
				Value:     strconv.Itoa(int(k.meterWh)),
				Context:   readingContext,
				Measurand: measurand,
				Location:  "Outlet",
				Unit:      "Wh",
			})
		case v16.MeasurandPower:
			values = append(values, v16.SampledValue{
				Value:     strconv.Itoa(int(math.Round(k.powerW))),
				Context:   readingContext,
				Measurand: measurand,
				Location:  "Outlet",
				Unit:      "W",
			})
		case v16.MeasurandPowerOffered:
			values = append(values, v16.SampledValue{
				Value:     strconv.Itoa(int(math.Round(c.offeredAt(k, now)))),
				Context:   readingContext,
				Measurand: measurand,
				Location:  "Outlet",
				Unit:      "W",
			})
		case v16.MeasurandCurrentOffered:
			voltage, phases := c.cfg.Model.Supply()
			values = append(values, v16.SampledValue{
				Value:     strconv.FormatFloat(c.offeredAt(k, now)/(voltage*float64(phases)), 'f', 1, 64),
				Context:   readingContext,
				Measurand: measurand,
				Location:  "Outlet",
				Unit:      "A",
			})
		case v16.MeasurandSoC:
			if k.ev == nil {
				continue
			}
			values = append(values, v16.SampledValue{
				Value:     strconv.Itoa(int(math.Round(k.ev.SoC() * 100))),
				Context:   readingContext,
				Measurand: measurand,
				Location:  "EV",
				Unit:      "Percent",
			})
		}
	}
	if len(values) == 0 {
		return nil
	}
	return &v16.MeterValue{Timestamp: v16.Time{Time: now}, SampledValue: values}
}
