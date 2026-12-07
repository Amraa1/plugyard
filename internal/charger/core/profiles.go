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

func (p ChargingProfile) PeriodAt(t, transactionStart time.Time) (LimitPeriod, bool) {
	if (!p.ValidFrom.IsZero() && t.Before(p.ValidFrom)) || (!p.ValidTo.IsZero() && !t.Before(p.ValidTo)) {
		return LimitPeriod{}, false
	}
	start := p.Start
	if p.Relative && !transactionStart.IsZero() {
		start = transactionStart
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

func (s *Simulation) strongest(scope ProfileScope, place model.Place, t, transactionStart time.Time) (float64, bool) {
	priority, limit := -1, 0.0
	for _, p := range s.Profiles {
		if p.Place != place || p.Scope != scope || p.Priority <= priority {
			continue
		}
		if period, ok := p.PeriodAt(t, transactionStart); ok {
			priority, limit = p.Priority, period.Limit
			if p.CurrentLimit {
				phases := s.phases
				if period.Phases != nil {
					phases = *period.Phases
				}
				limit = period.Limit * s.voltage * float64(phases)
			}
		}
	}
	return limit, priority >= 0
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
		if share := whole / float64(sharers); !limited || share < limit {
			limit, limited = share, true
		}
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
