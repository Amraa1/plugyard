package charger

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

// Fault is something wrong with a connector, or with the charger as a whole.
type Fault struct {
	Kind string `json:"kind,omitempty"`
	// Code accepts the native spelling in older files and action bodies.
	Code          string `json:"code,omitempty"`
	StopsCharging *bool  `json:"stopsCharging,omitempty"`
	// Info is free text about the fault.
	Info string `json:"info,omitempty"`
	// VendorCode is the vendor's own code for the fault.
	VendorCode string `json:"vendorCode,omitempty"`
}

type faultKind struct {
	name          string
	code          string
	keepsCharging bool
}

var faultKinds = []faultKind{
	{"ground-failure", "GroundFailure", false},
	{"over-current", "OverCurrentFailure", false},
	{"over-voltage", "OverVoltage", false},
	{"under-voltage", "UnderVoltage", false},
	{"high-temperature", "HighTemperature", false},
	{"connector-lock-failure", "ConnectorLockFailure", false},
	{"ev-communication-error", "EVCommunicationError", false},
	{"power-switch-failure", "PowerSwitchFailure", false},
	{"power-meter-failure", "PowerMeterFailure", false},
	{"internal-error", "InternalError", false},
	{"reader-failure", "ReaderFailure", true},
	{"weak-signal", "WeakSignal", true},
	{"local-list-conflict", "LocalListConflict", true},
	{"reset-failure", "ResetFailure", true},
	{"other", "OtherError", false},
}

func FaultKinds() string {
	names := make([]string, 0, len(faultKinds))
	for _, f := range faultKinds {
		names = append(names, f.name)
	}
	return strings.Join(names, ", ")
}

func (f Fault) word() string {
	if f.Kind != "" {
		return f.Kind
	}
	return f.Code
}

func (f Fault) kind() faultKind {
	for _, k := range faultKinds {
		if word := f.word(); word == k.name || word == k.code {
			return k
		}
	}
	return faultKind{}
}

// NormalizeFault translates either accepted spelling to the core fault.
func NormalizeFault(f Fault) (Fault, error) {
	kind := f.kind()
	switch {
	case f.Kind != "" && f.Code != "":
		return Fault{}, errors.New("give either kind or code for the fault")
	case kind.name == "":
		return Fault{}, fmt.Errorf("unknown fault %q: use %s", f.word(), FaultKinds())
	case len(f.Info) > 50 || len(f.VendorCode) > 50:
		return Fault{}, errors.New("the info and the vendor code may each be 50 characters at most")
	}
	f.Kind, f.Code = kind.name, ""
	return f, nil
}

func (f *Fault) Stops() bool {
	if f == nil {
		return false
	}
	if f.StopsCharging != nil {
		return *f.StopsCharging
	}
	return !f.kind().keepsCharging
}

func (f Fault) OCPPCode() string {
	return f.kind().code
}

// reboot is a request to reboot the charger.
type reboot struct {
	reason string
	hard   bool
}

var (
	errReboot  = errors.New("the charger is rebooting")
	errNetwork = errors.New("the network connection was taken down")
)

// connectorOrCharger returns the connector with the given number, where 0
// stands for the charger as a whole. The caller holds c.mu.
func (c *Charger) connectorOrCharger(id int) (*connector, error) {
	if id == 0 {
		return c.zero, nil
	}
	return c.connector(id)
}

func describe(k *connector) string {
	if k.id == 0 {
		return "the charger"
	}
	return fmt.Sprintf("connector %d", k.id)
}

// Fault makes a connector, or with connector 0 the charger as a whole,
// report a fault. A transaction running there ends.
func (c *Charger) Fault(connectorID int, fault Fault) (string, error) {
	fault, err := NormalizeFault(fault)
	if err != nil {
		return "", err
	}

	c.mu.Lock()
	defer c.unlock()
	if c.off {
		return "", errOff
	}
	k, err := c.connectorOrCharger(connectorID)
	if err != nil {
		return "", err
	}

	k.fault = &fault
	c.dirty = true
	outcome := "fault " + fault.OCPPCode() + " reported"
	c.event("%s: fault %s", describe(k), fault.OCPPCode())

	if !fault.Stops() {
		c.reportStatus(k)
		return outcome, nil
	}

	affected := []*connector{k}
	if k.id == 0 {
		affected = c.connectors
	}
	outcome += c.stopForFault(affected)
	c.reportStatus(k)
	return outcome, nil
}

func (c *Charger) stopForFault(affected []*connector) string {
	outcome := ""
	for _, a := range affected {
		if a.pending != nil {
			a.pending.timer.Stop()
			a.pending = nil
		}
		if a.tx != nil {
			outcome += ", " + c.stopTx(a, v16.ReasonOther, a.tx.idTag)
		}
		c.reportStatus(a)
	}
	return outcome
}

func (c *Charger) evseConnectors(evse int) []*connector {
	var connectors []*connector
	for _, k := range c.connectors {
		if k.EVSE == evse {
			connectors = append(connectors, k)
		}
	}
	return connectors
}

// FaultEVSE applies a fault to every connector belonging to the EVSE.
func (c *Charger) FaultEVSE(evse int, fault Fault) (string, error) {
	fault, err := NormalizeFault(fault)
	if err != nil {
		return "", err
	}
	connectors := c.evseConnectors(evse)
	if len(connectors) == 0 {
		return "", fmt.Errorf("the charger has no EVSE %d", evse)
	}
	if len(connectors) == 1 {
		return c.Fault(connectors[0].id, fault)
	}
	c.mu.Lock()
	defer c.unlock()
	if c.off {
		return "", errOff
	}
	for _, k := range connectors {
		k.evseFault = &fault
	}
	c.dirty = true
	c.event("EVSE %d: fault %s", evse, fault.OCPPCode())
	outcome := "fault " + fault.OCPPCode() + " reported"
	if fault.Stops() {
		return outcome + c.stopForFault(connectors), nil
	}
	for _, k := range connectors {
		c.reportStatus(k)
	}
	return outcome, nil
}

func (c *Charger) ClearEVSEFault(evse int) (string, error) {
	connectors := c.evseConnectors(evse)
	if len(connectors) == 0 {
		return "", fmt.Errorf("the charger has no EVSE %d", evse)
	}
	if len(connectors) == 1 {
		return c.ClearFault(connectors[0].id)
	}
	c.mu.Lock()
	defer c.unlock()
	if c.off {
		return "", errOff
	}
	fault := connectors[0].evseFault
	if fault == nil {
		return "", fmt.Errorf("EVSE %d has no fault", evse)
	}
	for _, k := range connectors {
		k.evseFault = nil
		c.reportStatus(k)
	}
	c.dirty = true
	c.event("EVSE %d: fault %s cleared", evse, fault.OCPPCode())
	return fmt.Sprintf("fault %s cleared", fault.OCPPCode()), nil
}

// ClearFault recovers a connector, or the charger as a whole, from its
// fault.
func (c *Charger) ClearFault(connectorID int) (string, error) {
	c.mu.Lock()
	defer c.unlock()
	if c.off {
		return "", errOff
	}
	k, err := c.connectorOrCharger(connectorID)
	if err != nil {
		return "", err
	}
	if k.fault == nil {
		return "", fmt.Errorf("%s has no fault", describe(k))
	}
	code := k.fault.OCPPCode()
	k.fault = nil
	c.dirty = true
	c.event("%s: fault %s cleared", describe(k), code)
	c.reportStatus(k)
	return fmt.Sprintf("fault %s cleared, %s is %s", code, describe(k), k.status), nil
}

// Offline takes the charger's network connection down. The charger keeps
// running and queues what it has to tell the CSMS. It stays away until
// Online, or for the given time when that is not zero.
func (c *Charger) Offline(d time.Duration) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.off:
		return "", errOff
	case c.netDown:
		return "", errors.New("the charger is already offline")
	}
	c.netDown = true
	c.signalNetwork()

	if d <= 0 {
		c.event("network connection taken down")
		return "offline", nil
	}
	c.event("network connection taken down for %s", d)
	c.netTimer = time.AfterFunc(d, func() { _, _ = c.Online() })
	return fmt.Sprintf("offline for %s", d), nil
}

// Online restores the network connection taken down by Offline.
func (c *Charger) Online() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.off:
		return "", errOff
	case !c.netDown:
		return "", errors.New("the charger was not taken offline; when it loses the CSMS by itself, it reconnects by itself")
	}
	c.netDown = false
	if c.netTimer != nil {
		c.netTimer.Stop()
		c.netTimer = nil
	}
	c.signalNetwork()
	c.event("network connection restored")
	return "online, connecting", nil
}

// signalNetwork wakes whoever waits for the network to change. The caller
// holds c.mu.
func (c *Charger) signalNetwork() {
	select {
	case c.network <- struct{}{}:
	default:
	}
}

// Reboot reboots the charger as a person at the charger would: transactions
// end, and the charger boots again.
func (c *Charger) Reboot() (string, error) {
	c.mu.Lock()
	off := c.off
	c.mu.Unlock()
	if off {
		return "", errOff
	}
	c.reboot(v16.ReasonReboot, false)
	return "rebooting", nil
}

// reboot ends the transactions with the given reason and has the charger
// boot again. A hard reboot drops the connection instead of closing it.
func (c *Charger) reboot(reason string, hard bool) {
	c.mu.Lock()
	connected := c.conn != nil
	if !connected {
		// With no connection there is nothing to restart but the charger's
		// own state: the transactions end, and the CSMS hears of it later.
		c.endForReboot(reason)
		c.event("rebooted")
	}
	c.unlock()
	if connected {
		select {
		case c.reboots <- reboot{reason: reason, hard: hard}:
		default:
		}
	}
}

// endForReboot ends what a reboot ends. The caller holds c.mu.
func (c *Charger) endForReboot(reason string) {
	for _, k := range c.connectors {
		if k.pending != nil {
			k.pending.timer.Stop()
			k.pending = nil
		}
		if k.tx != nil {
			c.stopTx(k, reason, k.tx.idTag)
		}
		c.reportStatus(k)
	}
}
