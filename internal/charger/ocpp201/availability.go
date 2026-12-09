package ocpp201

import (
	"slices"
	"time"

	model "github.com/Amraa1/plugyard/internal/model/definition"
)

func matches(scope, outlet model.Place) bool {
	return scope.EVSE == 0 || (scope.EVSE == outlet.EVSE && (scope.Connector == 0 || scope.Connector == outlet.Connector))
}

func (c *Charger) scheduled(k *outlet) bool {
	return c.resets[0] || c.resets[k.EVSE] ||
		slices.ContainsFunc(c.pendingAvailability, func(scope model.Place) bool { return matches(scope, k.Place) })
}

func (c *Charger) busy(scope model.Place) bool {
	for _, k := range c.sim.Connectors {
		if matches(scope, k.Place) && k.Tx != nil {
			return true
		}
	}
	return false
}

func (c *Charger) hasScope(scope model.Place) bool {
	switch {
	case scope.EVSE == 0:
		return scope.Connector == 0
	case scope.Connector == 0:
		return c.sim.EVSEs[scope.EVSE] != nil
	default:
		return c.sim.Outlet(scope) != nil
	}
}

func (c *Charger) changeAvailability(scope model.Place, inoperative bool, now time.Time) string {
	if !c.hasScope(scope) {
		return "Rejected"
	}
	c.pendingAvailability = slices.DeleteFunc(c.pendingAvailability, func(p model.Place) bool { return p == scope })
	if inoperative && c.busy(scope) {
		c.pendingAvailability = append(c.pendingAvailability, scope)
		c.save(now)
		return "Scheduled"
	}
	c.setAvailability(scope, inoperative)
	c.reportStatuses(now)
	c.save(now)
	return "Accepted"
}

func (c *Charger) setAvailability(scope model.Place, inoperative bool) {
	switch {
	case scope.EVSE == 0:
		c.sim.Device.Inoperative = inoperative
	case scope.Connector == 0:
		c.sim.EVSEs[scope.EVSE].Inoperative = inoperative
	default:
		c.sim.Outlet(scope).Inoperative = inoperative
	}
}

func (c *Charger) applyScheduled(now time.Time) {
	c.pendingAvailability = slices.DeleteFunc(c.pendingAvailability, func(scope model.Place) bool {
		if !c.hasScope(scope) {
			return true
		}
		if c.busy(scope) {
			return false
		}
		c.setAvailability(scope, true)
		return true
	})
	c.reportStatuses(now)
}

func (c *Charger) reset(evse int, reason string) {
	now := time.Now()
	for _, k := range c.sim.Connectors {
		if evse == 0 || evse == k.EVSE {
			c.finish(c.outlets[k], now, "ResetCommand", "ImmediateReset")
		}
	}
	if evse == 0 && c.bootReason != firmwareBootReason {
		c.bootReason = reason
		signal(c.reboot)
	}
	if len(c.sim.Profiles) != 0 {
		c.refreshOffers(now)
	}
	c.reportStatuses(now)
	c.save(now)
}
