package ocpp201

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
)

const cso = "CSO"

type profileCriteria struct {
	Purpose string `json:"chargingProfilePurpose,omitempty"`
	Stack   *int   `json:"stackLevel,omitempty"`
}

func (f profileCriteria) matches(p installedProfile, evse *int) bool {
	return (evse == nil || p.EVSE == *evse) &&
		(f.Purpose == "" || p.Profile.Purpose == f.Purpose) &&
		(f.Stack == nil || *p.Profile.Stack == *f.Stack)
}

type getProfilesRequest struct {
	ID       *int `json:"requestId"`
	EVSE     *int `json:"evseId"`
	Criteria *struct {
		profileCriteria
		IDs     []int    `json:"chargingProfileId"`
		Sources []string `json:"chargingLimitSource"`
	} `json:"chargingProfile"`
}

type reportProfiles struct {
	ID       int               `json:"requestId"`
	EVSE     int               `json:"evseId"`
	Source   string            `json:"chargingLimitSource"`
	More     bool              `json:"tbc"`
	Profiles []chargingProfile `json:"chargingProfile"`
}

func (c *Charger) getChargingProfiles(ctx context.Context, req getProfilesRequest) (any, *ocppj.CallError) {
	if req.ID == nil || *req.ID < 0 || req.Criteria == nil || (req.EVSE != nil && *req.EVSE < 0) {
		return nil, constraint("requestId and chargingProfile are required and IDs must be non-negative")
	}
	f := req.Criteria
	if len(f.IDs) > maxProfiles {
		return nil, constraint("too many charging profile IDs")
	}
	if len(f.Sources) > 0 && !slices.Contains(f.Sources, cso) {
		return answerStatus("NoProfiles"), nil
	}
	c.mu.Lock()
	byEVSE := make(map[int][]chargingProfile)
	for _, p := range c.profiles {
		if f.matches(p, req.EVSE) && (len(f.IDs) == 0 || slices.Contains(f.IDs, *p.Profile.ID)) {
			byEVSE[p.EVSE] = append(byEVSE[p.EVSE], p.Profile)
		}
	}
	conn := c.conn
	c.mu.Unlock()
	if len(byEVSE) == 0 {
		return answerStatus("NoProfiles"), nil
	}
	return ocppj.Reply{Payload: answerStatus("Accepted"), After: func() {
		if conn == nil {
			return
		}
		ids := slices.Sorted(maps.Keys(byEVSE))
		for i, evse := range ids {
			body := reportProfiles{ID: *req.ID, EVSE: evse, Source: cso, More: i+1 < len(ids), Profiles: byEVSE[evse]}
			if err := c.call(ctx, conn, "ReportChargingProfiles", body, nil); err != nil {
				c.event("could not send charging profile report %d: %v", *req.ID, err)
				return
			}
		}
	}}, nil
}

type clearProfilesRequest struct {
	ID       *int `json:"chargingProfileId"`
	Criteria *struct {
		profileCriteria
		EVSE *int `json:"evseId"`
	} `json:"chargingProfileCriteria"`
}

func (c *Charger) clearChargingProfiles(req clearProfilesRequest) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	matches := func(p installedProfile) bool {
		if req.ID != nil {
			return *p.Profile.ID == *req.ID
		}
		return req.Criteria == nil || req.Criteria.matches(p, req.Criteria.EVSE)
	}
	count := len(c.profiles)
	c.profiles = slices.DeleteFunc(c.profiles, matches)
	changed := len(c.profiles) != count
	for _, k := range c.outlets {
		if p := k.pendingProfile; p != nil && matches(p.installedProfile) {
			k.pendingProfile = nil
			changed = true
		}
		if r := k.remotePending; r != nil && r.profile != nil && matches(r.profile.installedProfile) {
			r.profile = nil
			changed = true
		}
	}
	if !changed {
		return answerStatus("Unknown")
	}
	now := time.Now()
	c.rebuildProfiles()
	c.refreshOffers(now)
	c.save(now)
	return answerStatus("Accepted")
}
