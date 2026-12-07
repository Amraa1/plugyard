package ocpp16

import (
	"errors"
	"fmt"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

// reboot is a request to reboot the charger.
type reboot struct {
	reason string
	hard   bool
}

// connectorOrCharger returns the connector with the given number, where 0
// stands for the charger as a whole. The caller holds c.mu.
func (c *Charger) connectorOrCharger(id int) (*connector, error) {
	if id == 0 {
		return c.zero, nil
	}
	return c.connector(id)
}

func (c *Charger) outletOrCharger(place model.Place) (*connector, error) {
	if (place == model.Place{}) {
		return c.zero, nil
	}
	return c.connectorAt(place)
}

func describe(k *connector) string {
	if k.id == 0 {
		return "the charger"
	}
	return fmt.Sprintf("connector %d", k.id)
}

// Fault makes a connector, or with connector 0 the charger as a whole,
// report a fault. A transaction running there ends.
func (c *Charger) Fault(place model.Place, fault Fault) (string, error) {
	fault, err := NormalizeFault(fault)
	if err != nil {
		return "", err
	}

	c.mu.Lock()
	defer c.unlock()
	if c.simulation.PoweredOff() {
		return "", core.ErrOff
	}
	k, err := c.outletOrCharger(place)
	if err != nil {
		return "", err
	}

	k.Fault = &fault
	c.dirty = true
	outcome := "fault " + faultCode(&fault) + " reported"
	c.event("%s: fault %s", describe(k), faultCode(&fault))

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
			a.setPending(nil)
		}
		if a.tx != nil {
			outcome += ", " + c.stopTx(a, v16.ReasonOther, a.tx.IDTag)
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
		return c.Fault(connectors[0].Place, fault)
	}
	c.mu.Lock()
	defer c.unlock()
	if c.simulation.PoweredOff() {
		return "", core.ErrOff
	}
	c.simulation.EVSEs[evse].Fault = &fault
	c.dirty = true
	c.event("EVSE %d: fault %s", evse, faultCode(&fault))
	outcome := "fault " + faultCode(&fault) + " reported"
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
		return c.ClearFault(connectors[0].Place)
	}
	c.mu.Lock()
	defer c.unlock()
	if c.simulation.PoweredOff() {
		return "", core.ErrOff
	}
	e := c.simulation.EVSEs[evse]
	fault := e.Fault
	if fault == nil {
		return "", fmt.Errorf("EVSE %d has no fault", evse)
	}
	e.Fault = nil
	for _, k := range connectors {
		c.reportStatus(k)
	}
	c.dirty = true
	c.event("EVSE %d: fault %s cleared", evse, faultCode(fault))
	return fmt.Sprintf("fault %s cleared", faultCode(fault)), nil
}

// ClearFault recovers a connector, or the charger as a whole, from its
// fault.
func (c *Charger) ClearFault(place model.Place) (string, error) {
	c.mu.Lock()
	defer c.unlock()
	if c.simulation.PoweredOff() {
		return "", core.ErrOff
	}
	k, err := c.outletOrCharger(place)
	if err != nil {
		return "", err
	}
	if k.Fault == nil {
		return "", fmt.Errorf("%s has no fault", describe(k))
	}
	code := faultCode(k.Fault)
	k.Fault = nil
	c.dirty = true
	c.event("%s: fault %s cleared", describe(k), code)
	c.reportStatus(k)
	return fmt.Sprintf("fault %s cleared, %s is %s", code, describe(k), k.status), nil
}

// Offline takes the charger's network connection down. The charger keeps
// running and queues what it has to tell the CSMS. It stays away until
// Online, or for the given time when that is not zero.
func (c *Charger) Offline(d time.Duration) (string, error) {
	return c.simulation.TakeOffline(&c.mu, d, c.event)
}

func (c *Charger) Online() (string, error) {
	return c.simulation.BringOnline(&c.mu, c.event)
}

// Reboot reboots the charger as a person at the charger would: transactions
// end, and the charger boots again.
func (c *Charger) Reboot() (string, error) {
	c.mu.Lock()
	off := c.simulation.PoweredOff()
	c.mu.Unlock()
	if off {
		return "", core.ErrOff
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
			k.setPending(nil)
		}
		if k.tx != nil {
			c.stopTx(k, reason, k.tx.IDTag)
		}
		c.reportStatus(k)
	}
}

var faultCodes = map[string]string{
	"ground-failure":         "GroundFailure",
	"over-current":           "OverCurrentFailure",
	"over-voltage":           "OverVoltage",
	"under-voltage":          "UnderVoltage",
	"high-temperature":       "HighTemperature",
	"connector-lock-failure": "ConnectorLockFailure",
	"ev-communication-error": "EVCommunicationError",
	"power-switch-failure":   "PowerSwitchFailure",
	"power-meter-failure":    "PowerMeterFailure",
	"internal-error":         "InternalError",
	"reader-failure":         "ReaderFailure",
	"weak-signal":            "WeakSignal",
	"local-list-conflict":    "LocalListConflict",
	"reset-failure":          "ResetFailure",
	"other":                  "OtherError",
}

func faultCode(f *Fault) string { return faultCodes[f.Kind] }

// NormalizeFault accepts the legacy 1.6 spelling as well as the physical kind.
func NormalizeFault(f Fault) (Fault, error) {
	if f.Kind != "" && f.Code != "" {
		return Fault{}, errors.New("give either kind or code for the fault")
	}
	word := f.Kind
	if word == "" {
		word = f.Code
	}
	kind := word
	for name, code := range faultCodes {
		if word == code {
			kind = name
			break
		}
	}
	switch {
	case !core.ValidFaultKind(kind):
		return Fault{}, fmt.Errorf("unknown fault %q: use %s", word, core.FaultKinds())
	case len(f.Info) > 50 || len(f.VendorCode) > 50:
		return Fault{}, errors.New("the info and the vendor code may each be 50 characters at most")
	}
	f.Kind, f.Code = kind, ""
	return f, nil
}
