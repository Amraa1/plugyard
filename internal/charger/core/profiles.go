package core

import (
	"time"

	model "github.com/Amraa1/plugyard/internal/model/definition"
)

type ProfileScope string

const (
	ChargerLimit       ProfileScope = "charger"
	TransactionDefault ProfileScope = "default"
	TransactionLimit   ProfileScope = "transaction"
)

// ChargingProfile is a schedule of power limits, with an empty place for a
// charger-wide profile. Adapters translate native units and assign their IDs.
type ChargingProfile struct {
	Place           model.Place   `json:"place,omitzero"`
	Scope           ProfileScope  `json:"scope"`
	Priority        int           `json:"priority"`
	ValidFrom       time.Time     `json:"validFrom,omitzero"`
	ValidTo         time.Time     `json:"validTo,omitzero"`
	Start           time.Time     `json:"start"`
	Relative        bool          `json:"relative,omitempty"`
	Repeat          time.Duration `json:"repeat,omitempty"`
	DurationSeconds *int          `json:"durationSeconds,omitempty"`
	CurrentLimit    bool          `json:"currentLimit,omitempty"`
	Periods         []LimitPeriod `json:"periods"`
}

type LimitPeriod struct {
	StartSeconds int     `json:"startSeconds"`
	Limit        float64 `json:"limit"`
	Phases       *int    `json:"phases,omitempty"`
}

func (p ChargingProfile) scheduleStart(ready time.Time) time.Time {
	if p.Relative && !ready.IsZero() {
		return ready
	}
	return p.Start
}

func (p ChargingProfile) PeriodAt(t, ready time.Time) (LimitPeriod, bool) {
	start := p.scheduleStart(ready)
	if (p.Relative && start.IsZero()) || (!p.ValidFrom.IsZero() && t.Before(p.ValidFrom)) ||
		(!p.ValidTo.IsZero() && !t.Before(p.ValidTo)) {
		return LimitPeriod{}, false
	}
	elapsed := t.Sub(start)
	if elapsed < 0 {
		return LimitPeriod{}, false
	}
	if p.Repeat > 0 {
		elapsed %= p.Repeat
	}
	if p.DurationSeconds != nil && elapsed >= time.Duration(*p.DurationSeconds)*time.Second {
		return LimitPeriod{}, false
	}
	var selected LimitPeriod
	found := false
	for _, period := range p.Periods {
		if time.Duration(period.StartSeconds)*time.Second <= elapsed {
			selected, found = period, true
		}
	}
	return selected, found
}

// NextChangeAfter finds the next schedule boundary without sampling every second.
func (p ChargingProfile) NextChangeAfter(at, ready time.Time) time.Time {
	start := p.scheduleStart(ready)
	if (p.Relative && start.IsZero()) || (!p.ValidTo.IsZero() && !at.Before(p.ValidTo)) {
		return time.Time{}
	}
	first := start
	if p.ValidFrom.After(first) {
		first = p.ValidFrom
	}
	if first.After(at) {
		if !p.ValidTo.IsZero() && !first.Before(p.ValidTo) {
			return time.Time{}
		}
		return first
	}
	next := p.ValidTo
	consider := func(candidate time.Time) {
		if candidate.After(at) && (next.IsZero() || candidate.Before(next)) {
			next = candidate
		}
	}
	if p.Repeat > 0 {
		elapsed := at.Sub(start)
		start = start.Add(elapsed - elapsed%p.Repeat)
		consider(start.Add(p.Repeat))
	}
	if p.DurationSeconds != nil {
		consider(start.Add(time.Duration(*p.DurationSeconds) * time.Second))
	}
	for _, period := range p.Periods {
		consider(start.Add(time.Duration(period.StartSeconds) * time.Second))
	}
	return next
}

func (s *Simulation) strongest(scope ProfileScope, place model.Place, t, transactionStart time.Time) (float64, bool) {
	limit, found := s.strongestAt(scope, place, false, t, transactionStart, nil)
	return limit.Watts, found
}

type PowerLimit struct {
	Watts  float64
	Phases int
	InAmps bool
}

func (s *Simulation) strongestAt(scope ProfileScope, place model.Place, includeDefault bool, t, start time.Time, pending *ChargingProfile) (PowerLimit, bool) {
	priority := -1
	var limit PowerLimit
	if pending != nil {
		if period, ok := pending.PeriodAt(t, start); ok {
			priority, limit = pending.Priority, s.periodPower(*pending, period)
		}
	}
	for _, p := range s.Profiles {
		if p.Scope != scope || p.Priority <= priority || (p.Place != place && !(includeDefault && p.Place == (model.Place{}))) {
			continue
		}
		if period, ok := p.PeriodAt(t, start); ok {
			priority, limit = p.Priority, s.periodPower(p, period)
		}
	}
	return limit, priority >= 0
}

func (s *Simulation) periodPower(p ChargingProfile, period LimitPeriod) PowerLimit {
	phases := s.phases
	if period.Phases != nil {
		phases = *period.Phases
	}
	watts := period.Limit
	if p.CurrentLimit {
		watts = watts * s.voltage * float64(phases)
	}
	return PowerLimit{Watts: watts, Phases: phases, InAmps: p.CurrentLimit}
}

// EVSELimitAt evaluates the transaction and default profiles before applying
// the shared charger cap. Ready is the start of the relative schedule.
func (s *Simulation) EVSELimitAt(evse int, at, ready time.Time, pending *ChargingProfile) (PowerLimit, bool) {
	place := model.Place{EVSE: evse}
	if limit, ok := s.strongestAt(TransactionLimit, place, false, at, ready, pending); ok {
		return limit, true
	}
	return s.strongestAt(TransactionDefault, place, true, at, ready, nil)
}

func (s *Simulation) ChargerPowerLimitAt(t time.Time) (PowerLimit, bool) {
	return s.strongestAt(ChargerLimit, model.Place{}, false, t, time.Time{}, nil)
}

// WithShare applies the charger-wide budget to an EVSE's local limit.
func (local PowerLimit) WithShare(limited bool, whole PowerLimit, sharers int) PowerLimit {
	phases := whole.Phases
	if limited {
		phases = min(local.Phases, phases)
	}
	// Current limits describe each phase. Compare them using the phases that
	// both limits allow, then give the EVSE its equal share of the charger cap.
	watts := shareLimit(local.wattsOn(phases), limited, whole.wattsOn(phases), sharers)
	return PowerLimit{Watts: watts, Phases: phases}
}

func (limit PowerLimit) wattsOn(phases int) float64 {
	if limit.InAmps && phases < limit.Phases {
		return limit.Watts * (float64(phases) / float64(limit.Phases))
	}
	return limit.Watts
}

func shareLimit(limit float64, limited bool, whole float64, sharers int) float64 {
	share := whole / float64(max(1, sharers))
	if !limited || share < limit {
		return share
	}
	return limit
}

func (s *Simulation) ChargerLimitAt(t time.Time) (float64, bool) {
	return s.strongest(ChargerLimit, model.Place{}, t, time.Time{})
}

func (s *Simulation) connectorLimitAt(k *Connector, t time.Time) (float64, bool) {
	transactionStart := t
	if k.Tx != nil {
		transactionStart = k.Tx.StartedAt
	}
	limit, limited := s.strongest(TransactionLimit, k.Place, t, transactionStart)
	if !limited {
		limit, limited = s.strongest(TransactionDefault, k.Place, t, transactionStart)
	}
	if !limited {
		limit, limited = s.strongest(TransactionDefault, model.Place{}, t, transactionStart)
	}
	if whole, ok := s.ChargerLimitAt(t); ok {
		sharers := 1
		for _, other := range s.Connectors {
			if other != k && other.Delivering && other.EV != nil && !other.HeldByEV {
				sharers++
			}
		}
		limit, limited = shareLimit(limit, limited, whole, sharers), true
	}
	return limit, limited
}

func (s *Simulation) OfferedAt(k *Connector, t time.Time) float64 {
	if limit, limited := s.connectorLimitAt(k, t); limited {
		return min(k.MaxPower, limit)
	}
	return k.MaxPower
}

func (s *Simulation) ApplyLimit(k *Connector, now time.Time) bool {
	if k.Tx == nil {
		k.LimitW, k.OfferedW, k.HeldByEVSE = NoLimit, k.MaxPower, false
		return false
	}
	limit, limited := s.connectorLimitAt(k, now)
	k.OfferedW = k.MaxPower
	if limited {
		k.OfferedW = min(k.MaxPower, limit)
	} else {
		limit = NoLimit
	}
	k.HeldByEVSE = k.OfferedW <= 0
	changed := limit != k.LimitW
	k.LimitW = limit
	return changed
}
