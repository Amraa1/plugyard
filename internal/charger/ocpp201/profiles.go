package ocpp201

import (
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

const (
	stationMaximum = "ChargingStationMaxProfile"
	defaultProfile = "TxDefaultProfile"
	txProfile      = "TxProfile"
	maxStack       = 10
	maxPeriods     = 24
	maxProfiles    = 20
)

type chargingProfile struct {
	ID          *int               `json:"id"`
	Stack       *int               `json:"stackLevel"`
	Purpose     string             `json:"chargingProfilePurpose"`
	Kind        string             `json:"chargingProfileKind"`
	Recurrency  string             `json:"recurrencyKind,omitempty"`
	ValidFrom   *time.Time         `json:"validFrom,omitempty"`
	ValidTo     *time.Time         `json:"validTo,omitempty"`
	Transaction *string            `json:"transactionId,omitempty"`
	Schedules   []chargingSchedule `json:"chargingSchedule"`
	CustomData  json.RawMessage    `json:"customData,omitempty"`
}

type chargingSchedule struct {
	ID          *int             `json:"id"`
	Start       *time.Time       `json:"startSchedule,omitempty"`
	Duration    *int             `json:"duration,omitempty"`
	Unit        string           `json:"chargingRateUnit"`
	MinimumRate *float64         `json:"minChargingRate,omitempty"`
	Periods     []chargingPeriod `json:"chargingSchedulePeriod"`
	SalesTariff json.RawMessage  `json:"salesTariff,omitempty"`
	CustomData  json.RawMessage  `json:"customData,omitempty"`
}

type chargingPeriod struct {
	Start      *int            `json:"startPeriod"`
	Limit      *float64        `json:"limit"`
	Phases     *int            `json:"numberPhases,omitempty"`
	PhaseToUse *int            `json:"phaseToUse,omitempty"`
	CustomData json.RawMessage `json:"customData,omitempty"`
}

type installedProfile struct {
	EVSE    int             `json:"evseId"`
	Profile chargingProfile `json:"profile"`
}

type remoteProfile struct {
	installedProfile
	limit core.ChargingProfile
}

type profileAnswer struct {
	statusAnswer
	Info *statusInfo `json:"statusInfo,omitempty"`
}

type statusInfo struct {
	Reason string `json:"reasonCode"`
}

func rejectProfile(reason string) profileAnswer {
	return profileAnswer{statusAnswer: answerStatus("Rejected"), Info: &statusInfo{Reason: reason}}
}

func (p chargingProfile) validate() string {
	if p.ID == nil || *p.ID < 0 || p.Stack == nil || *p.Stack < 0 || *p.Stack > maxStack {
		return "InvalidProfile"
	}
	if p.Purpose != stationMaximum && p.Purpose != defaultProfile && p.Purpose != txProfile {
		return "InvalidProfile"
	}
	if p.Transaction != nil && (p.Purpose != txProfile || len(*p.Transaction) == 0 || len(*p.Transaction) > 36) {
		return "InvalidProfile"
	}
	if p.ValidFrom != nil && p.ValidTo != nil && !p.ValidFrom.Before(*p.ValidTo) {
		return "InvalidProfile"
	}
	if len(p.Schedules) != 1 {
		return "InvalidSchedule"
	}
	s := p.Schedules[0]
	switch p.Kind {
	case "Relative":
		if s.Start != nil || p.Recurrency != "" || p.Purpose == stationMaximum {
			return "InvalidSchedule"
		}
	case "Absolute", "Recurring":
		if s.Start == nil || s.Start.IsZero() ||
			(p.Kind == "Absolute" && p.Recurrency != "") ||
			(p.Kind == "Recurring" && p.Recurrency != "Daily" && p.Recurrency != "Weekly") {
			return "InvalidSchedule"
		}
	default:
		return "InvalidProfile"
	}
	if s.Unit != "A" && s.Unit != "W" {
		return "UnsupportedRateUnit"
	}
	if s.ID == nil || *s.ID < 0 || len(s.Periods) == 0 || len(s.Periods) > maxPeriods ||
		(s.Duration != nil && (*s.Duration <= 0 || *s.Duration > math.MaxInt32)) ||
		(s.MinimumRate != nil && *s.MinimumRate < 0) {
		return "InvalidSchedule"
	}
	previous := -1
	for i, period := range s.Periods {
		if period.Start == nil || period.Limit == nil || *period.Start <= previous || *period.Start > math.MaxInt32 ||
			(i == 0 && *period.Start != 0) || *period.Limit < 0 || period.PhaseToUse != nil ||
			(period.Phases != nil && (*period.Phases < 1 || *period.Phases > 3)) ||
			(s.Duration != nil && *period.Start >= *s.Duration) {
			return "InvalidSchedule"
		}
		previous = *period.Start
	}
	return ""
}

func (p installedProfile) normalize(m *model.Model) core.ChargingProfile {
	s := p.Profile.Schedules[0]
	profile := core.ChargingProfile{
		Place: model.Place{EVSE: p.EVSE}, Priority: *p.Profile.Stack,
		Relative: p.Profile.Kind == "Relative", DurationSeconds: s.Duration, CurrentLimit: s.Unit == "A",
		Periods: make([]core.LimitPeriod, 0, len(s.Periods)),
	}
	switch p.Profile.Purpose {
	case stationMaximum:
		profile.Scope = core.ChargerLimit
	case defaultProfile:
		profile.Scope = core.TransactionDefault
	case txProfile:
		profile.Scope = core.TransactionLimit
	}
	if p.Profile.ValidFrom != nil {
		profile.ValidFrom = *p.Profile.ValidFrom
	}
	if p.Profile.ValidTo != nil {
		profile.ValidTo = *p.Profile.ValidTo
	}
	if s.Start != nil {
		profile.Start = *s.Start
	}
	switch p.Profile.Recurrency {
	case "Daily":
		profile.Repeat = 24 * time.Hour
	case "Weekly":
		profile.Repeat = 7 * 24 * time.Hour
	}
	_, phases := m.Supply()
	for _, period := range s.Periods {
		converted := core.LimitPeriod{StartSeconds: *period.Start, Limit: *period.Limit}
		if period.Phases != nil {
			n := min(phases, *period.Phases)
			converted.Phases = &n
		}
		profile.Periods = append(profile.Periods, converted)
	}
	return profile
}

func (c *Charger) rebuildProfiles() {
	c.sim.Profiles = c.sim.Profiles[:0]
	for _, p := range c.profiles {
		c.sim.Profiles = append(c.sim.Profiles, p.normalize(c.cfg.Model))
	}
}

func (c *Charger) installProfile(p installedProfile) {
	i := slices.IndexFunc(c.profiles, func(old installedProfile) bool { return *old.Profile.ID == *p.Profile.ID })
	if i < 0 {
		c.profiles = append(c.profiles, p)
	} else {
		c.profiles[i] = p
	}
	c.rebuildProfiles()
}

func (c *Charger) checkProfile(p installedProfile) string {
	if reason := p.Profile.validate(); reason != "" {
		return reason
	}
	if p.EVSE < 0 || (p.EVSE != 0 && c.sim.EVSEs[p.EVSE] == nil) {
		return "UnknownEVSE"
	}
	if (p.Profile.Purpose == stationMaximum && p.EVSE != 0) || (p.Profile.Purpose == txProfile && p.EVSE == 0) {
		return "InvalidProfile"
	}
	voltage, phases := c.cfg.Model.Supply()
	if s := p.Profile.Schedules[0]; s.Unit == "A" {
		for _, period := range s.Periods {
			if math.IsInf(*period.Limit*voltage*float64(phases), 0) {
				return "InvalidSchedule"
			}
		}
	}
	count := len(c.profiles)
	for _, old := range c.profiles {
		if *old.Profile.ID == *p.Profile.ID {
			count--
			continue
		}
		if conflictingProfiles(old, p) {
			return "DuplicateProfile"
		}
	}
	for _, k := range c.outlets {
		pending := k.pendingProfile
		if k.remotePending != nil && k.remotePending.profile != nil {
			pending = k.remotePending.profile
		}
		if pending != nil {
			if *pending.Profile.ID == *p.Profile.ID || conflictingProfiles(pending.installedProfile, p) {
				return "DuplicateProfile"
			}
			count++
		}
	}
	if count >= maxProfiles {
		return "ProfileLimitReached"
	}
	return ""
}

func (c *Charger) bindRemoteProfile(k *outlet) {
	if k.pendingProfile == nil || k.tx == nil {
		return
	}
	p := k.pendingProfile.installedProfile
	p.Profile.Transaction = &k.tx.ID
	k.pendingProfile = nil
	c.installProfile(p)
}

func (c *Charger) dropTransactionProfiles(id string) {
	count := len(c.profiles)
	c.profiles = slices.DeleteFunc(c.profiles, func(p installedProfile) bool {
		return p.Profile.Transaction != nil && *p.Profile.Transaction == id
	})
	if len(c.profiles) != count {
		c.rebuildProfiles()
	}
}

func conflictingProfiles(old, p installedProfile) bool {
	if old.Profile.Purpose != p.Profile.Purpose || *old.Profile.Stack != *p.Profile.Stack {
		return false
	}
	if p.Profile.Purpose == defaultProfile && (p.EVSE == 0 || old.EVSE == 0) && p.EVSE != old.EVSE {
		return true
	}
	if p.Profile.Purpose == txProfile {
		// Each EVSE has at most one current or pending transaction.
		return p.EVSE == old.EVSE
	}
	return p.EVSE == old.EVSE &&
		(old.Profile.ValidTo == nil || p.Profile.ValidFrom == nil || p.Profile.ValidFrom.Before(*old.Profile.ValidTo)) &&
		(p.Profile.ValidTo == nil || old.Profile.ValidFrom == nil || old.Profile.ValidFrom.Before(*p.Profile.ValidTo))
}

func (c *Charger) setChargingProfile(evse int, p chargingProfile) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	installed := installedProfile{EVSE: evse, Profile: p}
	if reason := c.checkProfile(installed); reason != "" {
		return rejectProfile(reason)
	}
	if p.Purpose == txProfile {
		if p.Transaction == nil || !slices.ContainsFunc(c.sim.EVSEs[evse].Connectors, func(k *core.Connector) bool {
			tx := c.outlets[k].tx
			return tx != nil && tx.ID == *p.Transaction
		}) {
			return rejectProfile("TxNotFound")
		}
	}
	now := time.Now()
	c.installProfile(installed)
	c.refreshOffers(now)
	c.save(now)
	return answerStatus("Accepted")
}
