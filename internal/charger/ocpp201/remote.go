package ocpp201

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
)

type statusAnswer struct {
	Status string `json:"status"`
}

func answerStatus(status string) statusAnswer { return statusAnswer{Status: status} }

func constraint(description string) *ocppj.CallError {
	return &ocppj.CallError{Code: ocppj.ErrPropertyConstraintViolation, Description: description}
}

func decode[T any](payload json.RawMessage) (T, *ocppj.CallError) {
	var req T
	if err := json.Unmarshal(payload, &req); err != nil {
		return req, &ocppj.CallError{Code: ocppj.ErrTypeConstraintViolation, Description: err.Error()}
	}
	return req, nil
}

func (c *Charger) handle(ctx context.Context, action string, payload json.RawMessage) (any, *ocppj.CallError) {
	switch action {
	case "GetLog":
		req, err := decode[logRequest](payload)
		if err != nil {
			return nil, err
		}
		return c.getLog(req)
	case "UpdateFirmware":
		req, err := decode[firmwareRequest](payload)
		if err != nil {
			return nil, err
		}
		return c.updateFirmware(req)
	case "SetChargingProfile":
		req, err := decode[struct {
			EVSE    *int             `json:"evseId"`
			Profile *chargingProfile `json:"chargingProfile"`
		}](payload)
		if err != nil {
			return nil, err
		}
		if req.EVSE == nil || req.Profile == nil {
			return nil, constraint("evseId and chargingProfile are required")
		}
		return c.setChargingProfile(*req.EVSE, *req.Profile), nil
	case "GetChargingProfiles":
		req, err := decode[getProfilesRequest](payload)
		if err != nil {
			return nil, err
		}
		return c.getChargingProfiles(ctx, req)
	case "ClearChargingProfile":
		req, err := decode[clearProfilesRequest](payload)
		if err != nil {
			return nil, err
		}
		return c.clearChargingProfiles(req), nil
	case "GetCompositeSchedule":
		req, err := decode[compositeRequest](payload)
		if err != nil {
			return nil, err
		}
		return c.composite(req), nil
	case "GetVariables":
		req, err := decode[struct {
			Data []variableRequest `json:"getVariableData"`
		}](payload)
		if err != nil {
			return nil, err
		}
		results, err := c.variables(req.Data, false)
		return struct {
			Results []variableResult `json:"getVariableResult"`
		}{results}, err
	case "SetVariables":
		req, err := decode[struct {
			Data []variableRequest `json:"setVariableData"`
		}](payload)
		if err != nil {
			return nil, err
		}
		results, err := c.variables(req.Data, true)
		return struct {
			Results []variableResult `json:"setVariableResult"`
		}{results}, err
	case "GetBaseReport", "GetReport":
		req, err := decode[reportRequest](payload)
		if err != nil {
			return nil, err
		}
		return c.report(ctx, req, action == "GetBaseReport")
	case "ChangeAvailability":
		req, err := decode[struct {
			Status string       `json:"operationalStatus"`
			EVSE   *evseAddress `json:"evse"`
		}](payload)
		if err != nil {
			return nil, err
		}
		if req.Status != "Operative" && req.Status != "Inoperative" {
			return nil, constraint("operationalStatus must be Operative or Inoperative")
		}
		if req.EVSE != nil && req.EVSE.ID <= 0 {
			return answerStatus("Rejected"), nil
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		return answerStatus(c.changeAvailability(placeOf(req.EVSE), req.Status == "Inoperative", time.Now())), nil
	case "UnlockConnector":
		req, err := decode[struct {
			EVSE      int `json:"evseId"`
			Connector int `json:"connectorId"`
		}](payload)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		k, lookupErr := c.outlet(model.Place{EVSE: req.EVSE, Connector: req.Connector})
		if lookupErr != nil {
			return answerStatus("UnknownConnector"), nil
		}
		return answerStatus(c.unlockConnector(k)), nil
	case "RequestStartTransaction":
		req, err := decode[remoteStartRequest](payload)
		if err != nil {
			return nil, err
		}
		return c.remoteStart(ctx, req)
	case "RequestStopTransaction":
		req, err := decode[struct {
			ID string `json:"transactionId"`
		}](payload)
		if err != nil {
			return nil, err
		}
		if req.ID == "" || len(req.ID) > 36 {
			return nil, constraint("transactionId must be 1 to 36 characters")
		}
		return c.remoteStop(req.ID), nil
	case "Reset":
		req, err := decode[struct {
			Type string `json:"type"`
			EVSE *int   `json:"evseId"`
		}](payload)
		if err != nil {
			return nil, err
		}
		if req.Type != "Immediate" && req.Type != "OnIdle" {
			return nil, constraint("reset type must be Immediate or OnIdle")
		}
		id := 0
		if req.EVSE != nil {
			id = *req.EVSE
			if id <= 0 {
				return answerStatus("Rejected"), nil
			}
		}
		return c.requestReset(id, req.Type), nil
	case "TriggerMessage":
		req, err := decode[struct {
			Message string       `json:"requestedMessage"`
			EVSE    *evseAddress `json:"evse"`
		}](payload)
		if err != nil {
			return nil, err
		}
		return c.trigger(ctx, req.Message, req.EVSE), nil
	case "DataTransfer":
		req, err := decode[struct {
			Vendor string `json:"vendorId"`
		}](payload)
		if err != nil {
			return nil, err
		}
		if req.Vendor == "" {
			return nil, constraint("vendorId is required")
		}
		if slices.Contains(c.cfg.Model.DataTransfer, req.Vendor) {
			return answerStatus("Accepted"), nil
		}
		return answerStatus("UnknownVendorId"), nil
	default:
		return nil, &ocppj.CallError{Code: ocppj.ErrNotImplemented, Description: action + " is not implemented"}
	}
}

func placeOf(evse *evseAddress) model.Place {
	if evse == nil {
		return model.Place{}
	}
	return model.Place{EVSE: evse.ID, Connector: evse.Connector}
}

type remoteStartRequest struct {
	EVSE            *int             `json:"evseId"`
	ID              *int             `json:"remoteStartId"`
	Token           *idToken         `json:"idToken"`
	ChargingProfile *chargingProfile `json:"chargingProfile"`
}

type remoteStartAnswer struct {
	statusAnswer
	TransactionID string `json:"transactionId,omitempty"`
}

type remoteReservation struct {
	connection *ocppj.Conn
	profile    *remoteProfile
}

func (c *Charger) remoteStart(ctx context.Context, req remoteStartRequest) (any, *ocppj.CallError) {
	if req.ID == nil || *req.ID < 0 || req.Token == nil {
		return nil, constraint("remoteStartId and a valid idToken are required")
	}
	if err := checkToken(*req.Token); err != nil {
		return nil, constraint(err.Error())
	}
	if req.EVSE != nil && *req.EVSE <= 0 {
		return answerStatus("Rejected"), nil
	}
	c.mu.Lock()
	var selected *outlet
	for _, connector := range c.sim.Connectors {
		k := c.outlets[connector]
		if (req.EVSE == nil || *req.EVSE == k.EVSE) && c.admits(k) && k.token == nil && !c.hasRemoteReservation(k) {
			if selected == nil || (k.EV != nil && selected.EV == nil) {
				selected = k
			}
		}
	}
	if selected == nil || c.sim.Connection != core.Online || c.sim.NetworkDown {
		c.mu.Unlock()
		return answerStatus("Rejected"), nil
	}
	conn := c.conn
	reservation := &remoteReservation{connection: conn}
	if p := req.ChargingProfile; p != nil {
		if p.Purpose != txProfile || p.Transaction != nil {
			c.mu.Unlock()
			return rejectProfile("InvalidProfile"), nil
		}
		installed := installedProfile{EVSE: selected.EVSE, Profile: *p}
		if reason := c.checkProfile(installed); reason != "" {
			c.mu.Unlock()
			return rejectProfile(reason), nil
		}
		reservation.profile = &remoteProfile{installedProfile: installed, limit: installed.normalize(c.cfg.Model)}
	}
	selected.remotePending = reservation
	token := *req.Token
	authorize := c.values["authorizeRemoteStart"] == "true" && token.Type != "Central" && token.Type != "NoAuthorization"
	res := remoteStartAnswer{statusAnswer: answerStatus("Accepted")}
	if selected.tx != nil {
		res.TransactionID = selected.tx.ID
	}
	current := selected.EV
	c.mu.Unlock()
	return ocppj.Reply{Payload: res, After: func() {
		var err error
		if authorize {
			err = c.authorize(ctx, conn, token)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if selected.remotePending != reservation || c.conn != reservation.connection {
			return
		}
		selected.remotePending = nil
		if err != nil {
			c.event("remote start %d: %v", *req.ID, err)
			now := time.Now()
			c.resumePlugStart(selected, now)
			c.save(now)
			return
		}
		if current == nil {
			for _, sibling := range selected.Parent.Connectors {
				if sibling.EV != nil {
					selected = c.outlets[sibling]
					break
				}
			}
		}
		if c.conn != conn || selected.token != nil || (current != nil && selected.EV != current) || !c.admits(selected) {
			now := time.Now()
			c.resumePlugStart(selected, now)
			c.save(now)
			return
		}
		now := time.Now()
		c.advance(selected, now)
		before := facts(selected)
		c.setToken(selected, &token, req.ID, now)
		selected.pendingProfile = reservation.profile
		c.bindRemoteProfile(selected)
		c.transition(selected, before, now, "RemoteStart", "", &token, true)
		c.save(now)
	}}, nil
}

// A plug-in may have deferred its configured authorization while a remote
// start held an EVSE reservation.
func (c *Charger) resumePlugStart(reserved *outlet, now time.Time) {
	for _, connector := range reserved.Parent.Connectors {
		k := c.outlets[connector]
		before := facts(k)
		c.authorizeOnPlug(k, now)
		if !before.authorized && k.AcceptedTag {
			c.transition(k, before, now, "Authorized", "", k.token, false)
		}
	}
}

func (c *Charger) hasRemoteReservation(k *outlet) bool {
	for _, connector := range k.Parent.Connectors {
		if c.outlets[connector].remotePending != nil {
			return true
		}
	}
	return false
}

func (c *Charger) remoteStop(id string) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range c.outlets {
		if k.tx != nil && k.tx.ID == id {
			return ocppj.Reply{Payload: answerStatus("Accepted"), After: func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				if k.tx != nil && k.tx.ID == id {
					now := time.Now()
					c.deauthorize(k, now, "RemoteStop", "Remote")
				}
			}}
		}
	}
	return answerStatus("Rejected")
}

func (c *Charger) requestReset(evse int, kind string) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	if evse != 0 && c.sim.EVSEs[evse] == nil {
		return answerStatus("Rejected")
	}
	status := "Accepted"
	if kind == "OnIdle" && c.busy(model.Place{EVSE: evse}) {
		status = "Scheduled"
	}
	return ocppj.Reply{Payload: answerStatus(status), After: func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if kind == "OnIdle" && c.busy(model.Place{EVSE: evse}) {
			c.resets[evse] = true
		} else {
			c.reset(evse, "RemoteReset")
		}
	}}
}

func (c *Charger) trigger(ctx context.Context, action string, addr *evseAddress) any {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.Contains([]string{"BootNotification", "Heartbeat", "StatusNotification", "MeterValues", "TransactionEvent", firmwareNotification, logNotification}, action) {
		return answerStatus("NotImplemented")
	}
	scope := placeOf(addr)
	if c.conn == nil {
		return answerStatus("Rejected")
	}
	if (action == firmwareNotification || action == logNotification) && addr != nil {
		return answerStatus("Rejected")
	}
	if addr != nil && (scope.EVSE < 0 || scope.Connector < 0 ||
		(scope.EVSE == 0 && action != "MeterValues") ||
		(scope.EVSE > 0 && c.sim.EVSEs[scope.EVSE] == nil) ||
		(scope.Connector != 0 && c.sim.Outlet(scope) == nil)) {
		return answerStatus("Rejected")
	}
	if (action == "TransactionEvent" && !c.busy(scope)) ||
		(action == "MeterValues" && c.values["alignedMeterValues"] == "") {
		return answerStatus("Rejected")
	}
	if action == "BootNotification" && c.bootReason != "" {
		return ocppj.Reply{Payload: answerStatus("Accepted"), After: func() { signal(c.triggerBoot) }}
	}
	conn := c.conn
	return ocppj.Reply{Payload: answerStatus("Accepted"), After: func() {
		now := time.Now()
		switch action {
		case "BootNotification":
			c.mu.Lock()
			boot := c.bootMessage("Triggered")
			c.mu.Unlock()
			_ = c.call(ctx, conn, action, boot, nil)
		case firmwareNotification:
			c.mu.Lock()
			defer c.mu.Unlock()
			c.queueCall(action, c.firmwareStatus())
		case logNotification:
			c.mu.Lock()
			defer c.mu.Unlock()
			c.queueCall(action, c.logStatus())
		case "Heartbeat":
			_ = c.call(ctx, conn, action, nil, nil)
		case "MeterValues", "StatusNotification", "TransactionEvent":
			c.mu.Lock()
			defer c.mu.Unlock()
			for _, connector := range c.sim.Connectors {
				k := c.outlets[connector]
				if !matches(scope, k.Place) {
					continue
				}
				switch action {
				case "StatusNotification":
					c.queueCall(action, statusNotification{now.UTC(), connectorStatus(&c.sim, connector), k.EVSE, k.Place.Connector})
				case "TransactionEvent":
					if k.tx != nil {
						c.record(k, now, "Updated", "Trigger", "", nil)
						c.save(now)
					}
				}
			}
			if action == "MeterValues" {
				c.sendMeterValues(scope, now, "Trigger")
			}
		}
	}}
}
