package ocpp16

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

// InstalledProfile is a charging profile the CSMS installed on a connector.
type InstalledProfile struct {
	// ConnectorID is the connector the profile is on, where 0 stands for the
	// charger as a whole.
	ConnectorID int `json:"connectorId"`
	// Installed is when the profile arrived. A schedule that names no start
	// of its own starts then.
	Installed time.Time           `json:"installed"`
	Profile   v16.ChargingProfile `json:"profile"`
}

// What the charger accepts in charging profiles. The CSMS can read these as
// configuration keys.
const (
	maxStackLevel      = 10
	maxSchedulePeriods = 24
	maxProfiles        = 20
	// maxCompositeDuration is the longest composite schedule the charger
	// works out, in seconds.
	maxCompositeDuration = 7 * 24 * 3600
)

func normalizeProfile(m *model.Model, p InstalledProfile) core.ChargingProfile {
	profile := p.Profile
	schedule := profile.ChargingSchedule
	out := core.ChargingProfile{
		Priority: profile.StackLevel, Start: p.Installed,
		Relative:        profile.ChargingProfileKind == v16.KindRelative,
		DurationSeconds: schedule.Duration,
		CurrentLimit:    schedule.ChargingRateUnit == v16.UnitAmps,
		Periods:         make([]core.LimitPeriod, 0, len(schedule.ChargingSchedulePeriod)),
	}
	switch profile.ChargingProfilePurpose {
	case v16.PurposeChargePointMax:
		out.Scope = core.ChargerLimit
	case v16.PurposeTxDefault:
		out.Scope = core.TransactionDefault
	case v16.PurposeTx:
		out.Scope = core.TransactionLimit
	}
	if mc := m.Connector(p.ConnectorID); mc != nil {
		out.Place = mc.Place()
	}
	if profile.ValidFrom != nil {
		out.ValidFrom = profile.ValidFrom.Time
	}
	if profile.ValidTo != nil {
		out.ValidTo = profile.ValidTo.Time
	}
	if !out.Relative && schedule.StartSchedule != nil {
		out.Start = schedule.StartSchedule.Time
	}
	if profile.ChargingProfileKind == v16.KindRecurring {
		out.Repeat = 24 * time.Hour
		if profile.RecurrencyKind == v16.RecurrencyWeekly {
			out.Repeat *= 7
		}
	}
	for _, period := range schedule.ChargingSchedulePeriod {
		out.Periods = append(out.Periods, core.LimitPeriod{StartSeconds: period.StartPeriod, Limit: period.Limit, Phases: period.NumberPhases})
	}
	return out
}

func (c *Charger) rebuildProfiles() {
	c.simulation.Profiles = c.simulation.Profiles[:0]
	for _, p := range c.profiles {
		c.simulation.Profiles = append(c.simulation.Profiles, normalizeProfile(c.cfg.Model, p))
	}
}

func (c *Charger) applyLimit(k *connector, now time.Time) {
	if c.simulation.ApplyLimit(k.Connector, now) {
		c.logLimit(k)
	}
}

func (c *Charger) logLimit(k *connector) {
	if k.LimitW != core.NoLimit {
		c.event("connector %d: a charging profile limits charging to %s", k.id, powerText(k.LimitW))
	} else {
		c.event("connector %d: no charging profile limits charging any more", k.id)
	}
}

func powerText(w float64) string {
	return model.Power(math.Round(w)).String()
}

// settle accounts for the charging of every connector up to now, under the
// limits as they are. The caller holds c.mu.
func (c *Charger) settle(now time.Time) {
	for _, k := range c.connectors {
		c.advance(k, now)
	}
}

// refreshLimits has every connector follow the charging profiles as they are
// now, and report a status that changed with them.
func (c *Charger) refreshLimits() {
	c.mu.Lock()
	defer c.unlock()
	now := time.Now()
	for _, k := range c.connectors {
		c.advance(k, now)
		c.reportStatus(k)
	}
}

// checkProfile says what is wrong with a charging profile, or returns "".
func checkProfile(p *v16.ChargingProfile) string {
	switch p.ChargingProfilePurpose {
	case v16.PurposeChargePointMax, v16.PurposeTxDefault, v16.PurposeTx:
	default:
		return fmt.Sprintf("unknown purpose %q", p.ChargingProfilePurpose)
	}
	switch p.ChargingProfileKind {
	case v16.KindAbsolute, v16.KindRelative:
	case v16.KindRecurring:
		if p.RecurrencyKind != v16.RecurrencyDaily && p.RecurrencyKind != v16.RecurrencyWeekly {
			return "a Recurring profile needs a recurrencyKind of Daily or Weekly"
		}
	default:
		return fmt.Sprintf("unknown kind %q", p.ChargingProfileKind)
	}
	if p.StackLevel < 0 || p.StackLevel > maxStackLevel {
		return fmt.Sprintf("stack level %d is outside 0 to %d", p.StackLevel, maxStackLevel)
	}
	if p.ValidFrom != nil && p.ValidTo != nil && !p.ValidTo.After(p.ValidFrom.Time) {
		return "validTo is not after validFrom"
	}

	schedule := &p.ChargingSchedule
	if schedule.ChargingRateUnit != v16.UnitAmps && schedule.ChargingRateUnit != v16.UnitWatts {
		return fmt.Sprintf("unknown charging rate unit %q", schedule.ChargingRateUnit)
	}
	if schedule.Duration != nil && *schedule.Duration < 0 {
		return "the duration is negative"
	}
	periods := schedule.ChargingSchedulePeriod
	switch {
	case len(periods) == 0:
		return "the schedule has no periods"
	case len(periods) > maxSchedulePeriods:
		return fmt.Sprintf("the schedule has more than %d periods", maxSchedulePeriods)
	case periods[0].StartPeriod != 0:
		return "the first period does not start at 0"
	}
	for i, period := range periods {
		switch {
		case i > 0 && period.StartPeriod <= periods[i-1].StartPeriod:
			return "the periods are not in order"
		case period.Limit < 0 || math.IsNaN(period.Limit) || math.IsInf(period.Limit, 0):
			return "a limit is not a number of zero or more"
		case period.NumberPhases != nil && (*period.NumberPhases < 1 || *period.NumberPhases > 3):
			return "numberPhases is outside 1 to 3"
		}
	}
	return ""
}

// install puts a charging profile on a connector, in place of one with the
// same ID, or with the same purpose and stack level on that connector. It
// reports whether there was room. The caller holds c.mu.
func (c *Charger) install(connectorID int, p v16.ChargingProfile, now time.Time) bool {
	kept := slices.DeleteFunc(slices.Clone(c.profiles), func(old InstalledProfile) bool {
		return old.Profile.ChargingProfileID == p.ChargingProfileID ||
			(old.ConnectorID == connectorID &&
				old.Profile.ChargingProfilePurpose == p.ChargingProfilePurpose &&
				old.Profile.StackLevel == p.StackLevel)
	})
	if len(kept) >= maxProfiles {
		return false
	}
	c.profiles = append(kept, InstalledProfile{ConnectorID: connectorID, Installed: now, Profile: p})
	c.rebuildProfiles()
	c.dirty = true
	return true
}

// dropTxProfiles removes the TxProfiles of a connector: they end with their
// transaction. The caller holds c.mu.
func (c *Charger) dropTxProfiles(connectorID int) {
	c.profiles = slices.DeleteFunc(c.profiles, func(p InstalledProfile) bool {
		return p.ConnectorID == connectorID && p.Profile.ChargingProfilePurpose == v16.PurposeTx
	})
	c.rebuildProfiles()
}

// installTx gives the transaction that just started on a connector the
// TxProfile that came with its RemoteStartTransaction. The caller holds c.mu.
func (c *Charger) installTx(k *connector, p *v16.ChargingProfile) {
	if p == nil || k.tx == nil {
		return
	}
	now := time.Now()
	if !c.install(k.id, *p, now) {
		c.event("connector %d: the charging profile of the remote start was dropped, %d profiles are installed already", k.id, maxProfiles)
		return
	}
	c.event("connector %d: charging profile %d of the remote start installed", k.id, p.ChargingProfileID)
	c.applyLimit(k, now)
}

func (c *Charger) setChargingProfile(req v16.SetChargingProfileRequest) string {
	c.mu.Lock()
	defer c.unlock()

	p := req.CsChargingProfiles
	reject := func(format string, args ...any) string {
		c.event("the CSMS sent charging profile %d, which was rejected: %s", p.ChargingProfileID, fmt.Sprintf(format, args...))
		return v16.StatusRejected
	}

	var k *connector
	if req.ConnectorID != 0 {
		found, err := c.connector(req.ConnectorID)
		if err != nil {
			return reject("%v", err)
		}
		k = found
	}
	if problem := checkProfile(&p); problem != "" {
		return reject("%s", problem)
	}
	switch p.ChargingProfilePurpose {
	case v16.PurposeChargePointMax:
		if k != nil {
			return reject("a ChargePointMaxProfile belongs on connector 0")
		}
	case v16.PurposeTx:
		switch {
		case k == nil:
			return reject("a TxProfile belongs on the connector of its transaction, not on connector 0")
		case k.tx == nil:
			return reject("connector %d has no transaction for a TxProfile", k.id)
		case p.TransactionID != nil && *p.TransactionID != k.tx.id:
			return reject("transaction %d is not the one on connector %d", *p.TransactionID, k.id)
		}
	}

	// What was delivered until now is counted under the old limits.
	now := time.Now()
	c.settle(now)
	if !c.install(req.ConnectorID, p, now) {
		return reject("%d profiles are installed already", maxProfiles)
	}
	c.event("the CSMS installed charging profile %d (%s, stack level %d) on connector %d",
		p.ChargingProfileID, p.ChargingProfilePurpose, p.StackLevel, req.ConnectorID)
	c.after(c.refreshLimits)
	return v16.StatusAccepted
}

func (c *Charger) clearChargingProfile(req v16.ClearChargingProfileRequest) string {
	c.mu.Lock()
	defer c.unlock()

	now := time.Now()
	c.settle(now)
	before := len(c.profiles)
	c.profiles = slices.DeleteFunc(c.profiles, func(p InstalledProfile) bool {
		switch {
		case req.ID != nil && *req.ID != p.Profile.ChargingProfileID,
			req.ConnectorID != nil && *req.ConnectorID != p.ConnectorID,
			req.ChargingProfilePurpose != "" && req.ChargingProfilePurpose != p.Profile.ChargingProfilePurpose,
			req.StackLevel != nil && *req.StackLevel != p.Profile.StackLevel:
			return false
		}
		return true
	})
	removed := before - len(c.profiles)
	if removed == 0 {
		c.event("the CSMS asked to clear charging profiles, and none matched")
		return v16.StatusUnknown
	}
	c.dirty = true
	c.rebuildProfiles()
	c.event("the CSMS cleared %d charging profile(s)", removed)
	c.after(c.refreshLimits)
	return v16.StatusAccepted
}

// compositeSchedule answers GetCompositeSchedule: the limit that results
// from every installed profile, second by second from now.
func (c *Charger) compositeSchedule(req v16.GetCompositeScheduleRequest) v16.GetCompositeScheduleResponse {
	rejected := v16.GetCompositeScheduleResponse{Status: v16.StatusRejected}
	unit := req.ChargingRateUnit
	if unit == "" {
		unit = v16.UnitWatts
	}
	if (unit != v16.UnitAmps && unit != v16.UnitWatts) || req.Duration <= 0 {
		return rejected
	}
	duration := min(req.Duration, maxCompositeDuration)

	c.mu.Lock()
	defer c.mu.Unlock()
	targets := c.connectors
	if req.ConnectorID != 0 {
		k, err := c.connector(req.ConnectorID)
		if err != nil {
			return rejected
		}
		targets = []*connector{k}
	}

	voltage, phases := c.cfg.Model.Supply()
	now := time.Now()
	start := v16.Time{Time: now}
	schedule := &v16.ChargingSchedule{Duration: &duration, StartSchedule: &start, ChargingRateUnit: unit}
	last := 0.0
	for second := 0; second < duration; second++ {
		t := now.Add(time.Duration(second) * time.Second)
		watts := 0.0
		for _, k := range targets {
			watts += c.simulation.OfferedAt(k.Connector, t)
		}
		if req.ConnectorID == 0 {
			// The connectors together never get more than the whole charger.
			if whole, ok := c.simulation.ChargerLimitAt(t); ok {
				watts = min(watts, whole)
			}
		}

		period := v16.ChargingSchedulePeriod{StartPeriod: second, Limit: math.Round(watts*10) / 10}
		if unit == v16.UnitAmps {
			period.Limit = math.Round(watts/(voltage*float64(phases))*10) / 10
			n := phases
			period.NumberPhases = &n
		}
		if second == 0 || period.Limit != last {
			schedule.ChargingSchedulePeriod = append(schedule.ChargingSchedulePeriod, period)
			last = period.Limit
		}
	}

	id := req.ConnectorID
	return v16.GetCompositeScheduleResponse{
		Status:           v16.StatusAccepted,
		ConnectorID:      &id,
		ScheduleStart:    &start,
		ChargingSchedule: schedule,
	}
}
