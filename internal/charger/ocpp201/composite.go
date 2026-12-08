package ocpp201

import (
	"maps"
	"math"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
)

const (
	maxForecastSeconds = 7 * 24 * 60 * 60
	maxForecastPeriods = 1024 // OCPP CompositeScheduleType
)

type compositeRequest struct {
	EVSE     *int   `json:"evseId"`
	Duration *int   `json:"duration"`
	Unit     string `json:"chargingRateUnit"`
}

type compositeResponse struct {
	statusAnswer
	Schedule compositeSchedule `json:"schedule"`
}

type compositeSchedule struct {
	EVSE     int               `json:"evseId"`
	Duration int               `json:"duration"`
	Start    time.Time         `json:"scheduleStart"`
	Unit     string            `json:"chargingRateUnit"`
	Periods  []compositePeriod `json:"chargingSchedulePeriod"`
}

type compositePeriod struct {
	Start  int     `json:"startPeriod"`
	Limit  float64 `json:"limit"`
	Phases int     `json:"numberPhases,omitempty"`
}

type forecastEVSE struct {
	id       int
	ready    time.Time
	maxPower float64
	pending  *core.ChargingProfile
	offer    core.PowerLimit
	limited  bool
}

func (c *Charger) forecastEVSEs(start time.Time) []forecastEVSE {
	result := make([]forecastEVSE, 0, len(c.sim.EVSEs))
	for _, id := range slices.Sorted(maps.Keys(c.sim.EVSEs)) {
		evse := c.sim.EVSEs[id]
		var candidate *outlet
		for _, connector := range evse.Connectors {
			k := c.outlets[connector]
			if k.InUse() {
				if c.available(k) {
					candidate = k
				} else {
					candidate = nil
				}
				break
			}
			if c.available(k) && !c.scheduled(k) && (candidate == nil || k.MaxPower > candidate.MaxPower) {
				candidate = k
			}
		}
		if candidate != nil {
			entry := forecastEVSE{id: id, ready: start, maxPower: candidate.MaxPower}
			if !candidate.readyAt.IsZero() {
				entry.ready = candidate.readyAt
				if candidate.pendingProfile != nil {
					entry.pending = &candidate.pendingProfile.limit
				}
			}
			result = append(result, entry)
		}
	}
	return result
}

func (c *Charger) forecastAt(evse int, inputs []forecastEVSE, at time.Time, phases int) core.PowerLimit {
	sharers := 0
	for i := range inputs {
		entry := &inputs[i]
		entry.offer, entry.limited = c.sim.EVSELimitAt(entry.id, at, entry.ready, entry.pending)
		if !entry.limited || entry.offer.Watts > 0 {
			sharers++
		}
	}
	cap, capped := c.sim.ChargerPowerLimitAt(at)
	total := core.PowerLimit{Phases: phases}
	if capped {
		total.Phases = cap.Phases
	}
	for _, entry := range inputs {
		if evse != 0 && entry.id != evse {
			continue
		}
		offer := core.PowerLimit{Watts: entry.maxPower, Phases: phases}
		switch {
		case capped:
			offer = entry.offer.WithShare(entry.limited, cap, sharers)
		case entry.limited:
			offer = entry.offer
		}
		total.Watts += min(entry.maxPower, offer.Watts)
		if evse != 0 {
			total.Phases = offer.Phases
		}
	}
	return total
}

func (c *Charger) nextForecastBoundary(inputs []forecastEVSE, at, end time.Time) time.Time {
	next := end
	consider := func(p core.ChargingProfile, ready time.Time) {
		if boundary := p.NextChangeAfter(at, ready); !boundary.IsZero() && boundary.Before(next) {
			next = boundary
		}
	}
	for _, p := range c.sim.Profiles {
		if !p.Relative {
			consider(p, time.Time{})
			continue
		}
		for _, entry := range inputs {
			if p.Place.EVSE == 0 || p.Place.EVSE == entry.id {
				consider(p, entry.ready)
			}
		}
	}
	for _, entry := range inputs {
		if entry.pending != nil {
			consider(*entry.pending, entry.ready)
		}
	}
	return next
}

func (c *Charger) composite(req compositeRequest) any {
	if req.EVSE == nil || req.Duration == nil || *req.Duration < 1 || *req.Duration > maxForecastSeconds ||
		(req.Unit != "" && req.Unit != "A" && req.Unit != "W") {
		return answerStatus("Rejected")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if *req.EVSE != 0 && c.sim.EVSEs[*req.EVSE] == nil {
		return answerStatus("Rejected")
	}
	start := time.Now().UTC().Truncate(time.Millisecond)
	end := start.Add(time.Duration(*req.Duration) * time.Second)
	unit := req.Unit
	if unit == "" {
		unit = "W"
	}
	voltage, supplyPhases := c.cfg.Model.Supply()
	schedule := compositeSchedule{EVSE: *req.EVSE, Duration: *req.Duration, Start: start, Unit: unit}
	inputs := c.forecastEVSEs(start)
	for second := 0; second < *req.Duration; {
		at := start.Add(time.Duration(second) * time.Second)
		limit := c.forecastAt(*req.EVSE, inputs, at, supplyPhases)
		period := compositePeriod{Start: second, Limit: limit.Watts}
		if unit == "A" {
			period.Limit = period.Limit / voltage / float64(limit.Phases)
			period.Phases = limit.Phases
		}
		period.Limit = math.Floor(period.Limit*10) / 10
		if math.IsNaN(period.Limit) || math.IsInf(period.Limit, 0) {
			return answerStatus("Rejected")
		}
		if !sameOffer(schedule.Periods, period) {
			if len(schedule.Periods) == maxForecastPeriods {
				return answerStatus("Rejected")
			}
			schedule.Periods = append(schedule.Periods, period)
		}
		next := c.nextForecastBoundary(inputs, at, end).Sub(start)
		second = int((next + time.Second - 1) / time.Second)
	}
	return compositeResponse{statusAnswer: answerStatus("Accepted"), Schedule: schedule}
}

func sameOffer(periods []compositePeriod, period compositePeriod) bool {
	if len(periods) == 0 {
		return false
	}
	previous := periods[len(periods)-1]
	return previous.Limit == period.Limit && previous.Phases == period.Phases
}
