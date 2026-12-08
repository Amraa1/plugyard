package ocpp201

import (
	"math"
	"strconv"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
)

func (c *Charger) readyToCharge(k *outlet) bool {
	return k.EV != nil && k.AcceptedTag && !k.EV.Full() && c.available(k)
}

func (c *Charger) offer(k *outlet, now time.Time) (core.PowerLimit, float64) {
	_, phases := c.cfg.Model.Supply()
	maximum := core.PowerLimit{Watts: k.MaxPower, Phases: phases}
	if k.readyAt.IsZero() || (len(c.sim.Profiles) == 0 && k.pendingProfile == nil) {
		return maximum, core.NoLimit
	}
	limit, limited := c.localLimit(k, now)
	if whole, capped := c.sim.ChargerPowerLimitAt(now); capped {
		sharers := 0
		for _, connector := range c.sim.Connectors {
			other := c.outlets[connector]
			if c.readyToCharge(other) {
				local, hasLimit := c.localLimit(other, now)
				if !hasLimit || local.Watts > 0 {
					sharers++
				}
			}
		}
		limit, limited = limit.WithShare(limited, whole, sharers), true
	}
	if limited {
		return core.PowerLimit{Watts: min(k.MaxPower, limit.Watts), Phases: limit.Phases}, limit.Watts
	}
	return maximum, core.NoLimit
}

func (c *Charger) localLimit(k *outlet, now time.Time) (core.PowerLimit, bool) {
	var pending *core.ChargingProfile
	if k.pendingProfile != nil {
		pending = &k.pendingProfile.limit
	}
	return c.sim.EVSELimitAt(k.EVSE, now, k.readyAt, pending)
}

func (c *Charger) refreshOffers(now time.Time) {
	for _, connector := range c.sim.Connectors {
		c.advance(c.outlets[connector], now)
	}
	for _, connector := range c.sim.Connectors {
		c.refreshOffer(c.outlets[connector], now)
	}
}

func (c *Charger) refreshOffer(k *outlet, now time.Time) bool {
	offer, limit := c.offer(k, now)
	if offer.Watts == k.OfferedW && limit == k.LimitW && (k.offerPhases == 0 || offer.Phases == k.offerPhases) {
		return false
	}
	c.changeCharging(k, facts(k), now, "ChargingStateChanged", "", nil, false)
	return true
}

func (c *Charger) significantRateChange(previous, current float64) bool {
	if previous <= 0 || current <= 0 || previous == current {
		return false
	}
	threshold, err := strconv.ParseFloat(c.values["limitChangeSignificance"], 64)
	if err != nil {
		threshold = 10
	}
	return math.Abs(current-previous)/previous >= threshold/100
}
