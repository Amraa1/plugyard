package ocpp16

import (
	"fmt"
	"github.com/Amraa1/plugyard/internal/charger/core"

	"strconv"

	"time"

	model "github.com/Amraa1/plugyard/internal/model/definition"
	"slices"
)

func (c *Charger) renew(k *connector, now time.Time) {
	switch c.simulation.Renew(k.Connector, now) {
	case core.EVArrived:
		p := k.Renewal.EV.Params
		c.dirty = true
		c.event("connector %d: a fresh EV plugged in (%s kWh, %.0f%%)", k.id, strconv.FormatFloat(p.BatteryWh/1000, 'f', -1, 64), p.SoC*100)
		if c.cfg.Model.StartOn == model.StartOnPlug && c.blocked(k) == "" {
			c.startTx(k, c.cfg.Model.StartTag, "", model.DefaultTagType)
		}
		c.reportStatus(k)
	case core.EVDeparted:
		c.dirty = true
		c.event("connector %d: the EV is full and left; a fresh one arrives in %s", k.id, k.Renewal.EV.Renew)
		c.reportStatus(k)
	}
}

// declare puts the charger in its declared state. It runs before the
// charger is powered on, after its saved state is restored.
func (c *Charger) declare(d *Declared) {
	resolved := *d
	resolved.Fault = normalizeLegacyFault(resolved.Fault)
	resolved.Connectors = slices.Clone(resolved.Connectors)
	for i := range resolved.Connectors {
		dk := &resolved.Connectors[i]
		dk.Fault = normalizeLegacyFault(dk.Fault)
	}
	c.simulation.ApplyDeclared(&resolved, c.cfg.Model)
	if resolved.Connection == Offline {
		c.recovered = append(c.recovered, "offline, as its site file declares")
	}
	for _, dk := range resolved.Connectors {
		k, err := c.connectorOrCharger(dk.NativeID(c.cfg.Model))
		if err != nil {
			continue
		}
		if dk.Fault != nil {
			at := describe(k)
			if dk.WholeEVSE {
				at = fmt.Sprintf("EVSE %d", dk.EVSE)
			}
			c.recovered = append(c.recovered, fmt.Sprintf("%s: fault %s, as its site file declares", at, faultCode(dk.Fault)))
		}
		if k.id != 0 && dk.EV != nil {
			p := dk.EV.Params
			c.recovered = append(c.recovered, fmt.Sprintf("connector %d: EV plugged in (%s kWh, %.0f%%), as its site file declares",
				k.id, strconv.FormatFloat(p.BatteryWh/1000, 'f', -1, 64), p.SoC*100))
		}
	}
	c.zero.status, c.zero.code = c.zero.currentStatus(), c.zero.errorCode()
	for _, k := range c.connectors {
		k.status, k.code = k.currentStatus(), k.errorCode()
	}
}

// arrive starts the transactions the declared EVs bring on a model that
// starts on plug-in: a declared EV is a new arrival each time the charger
// powers on. The CSMS hears of them once the charger has booted.
func (c *Charger) arrive() {
	d := c.cfg.Declared
	if d == nil || c.cfg.Model.StartOn != model.StartOnPlug {
		return
	}
	c.mu.Lock()
	defer c.unlock()
	for _, dk := range d.Connectors {
		if dk.EV == nil {
			continue
		}
		k, err := c.connector(dk.NativeID(c.cfg.Model))
		if err != nil || k.EV == nil || k.tx != nil || c.blocked(k) != "" {
			continue
		}
		c.startTx(k, c.cfg.Model.StartTag, "", model.DefaultTagType)
		c.reportStatus(k)
	}
}
