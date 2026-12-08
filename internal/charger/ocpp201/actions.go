package ocpp201

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/ev"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
)

var errUnsupported = errors.New("the operation is not supported by this OCPP version")

func (c *Charger) Offline(d time.Duration) (string, error) {
	return c.sim.TakeOffline(&c.mu, d, c.event)
}

func (c *Charger) Online() (string, error) { return c.sim.BringOnline(&c.mu, c.event) }

func (c *Charger) Reboot() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sim.PoweredOff() {
		return "", core.ErrOff
	}
	c.reset(0, "LocalReset")
	return "rebooting", nil
}

func (c *Charger) Fail(string) (string, error) { return "", errUnsupported }

func (c *Charger) outlet(place model.Place) (*outlet, error) {
	if c.sim.PoweredOff() {
		return nil, core.ErrOff
	}
	k := c.outlets[c.sim.Outlet(place)]
	if k == nil {
		return nil, fmt.Errorf("EVSE %d has no connector %d", place.EVSE, place.Connector)
	}
	return k, nil
}

func (c *Charger) Plug(_ context.Context, place model.Place, params ev.Params) (string, error) {
	if err := params.Validate(); err != nil {
		return "", err
	}
	c.mu.Lock()
	now := time.Now()
	k, err := c.outlet(place)
	if err == nil {
		switch {
		case k.EV != nil:
			err = errors.New("an EV is already plugged in")
		case c.available(k):
			c.attachRemoteStart(k, now)
		}
		if err == nil && c.sim.SiblingInUse(k.Connector) {
			err = errors.New("another connector of this EVSE is already in use")
		}
	}
	if err != nil {
		c.mu.Unlock()
		return "", err
	}
	before := facts(k)
	k.Plug(params)
	k.remoteWaiting = false
	k.waitUntil = time.Time{}
	k.CableLocked = true
	c.freshArrival(k, before, now)
	c.save(now)
	c.mu.Unlock()
	return "plugged in", nil
}

func (c *Charger) Unplug(place model.Place) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k, err := c.outlet(place)
	if err != nil {
		return "", err
	}
	if k.EV == nil {
		return "", errors.New("no EV is plugged in")
	}
	now := time.Now()
	c.advance(k, now)
	before, token := facts(k), k.token
	k.Unplug()
	k.autoAuth = nil
	c.setToken(k, nil, nil, now)
	k.CableLocked = false
	c.transition(k, before, now, "EVCommunicationLost", "EVDisconnected", token, false)
	c.save(now)
	return "unplugged", nil
}

type idToken struct {
	ID   string `json:"idToken"`
	Type string `json:"type"`
}

var tokenTypes = []string{"Central", "eMAID", "ISO14443", "ISO15693", "KeyCode", "Local", "MacAddress", "NoAuthorization"}

func checkToken(token idToken) error {
	if !slices.Contains(tokenTypes, token.Type) {
		return fmt.Errorf("tag type %q is not supported by OCPP 2.0.1", token.Type)
	}
	if utf8.RuneCountInString(token.ID) > Protocol.TagLength ||
		(token.ID == "" && token.Type != "NoAuthorization") || (token.ID != "" && token.Type == "NoAuthorization") {
		return fmt.Errorf("OCPP 2.0.1 requires a tag of 1 to %d characters, or an empty NoAuthorization token", Protocol.TagLength)
	}
	return nil
}

type authResponse struct {
	IDTokenInfo struct {
		Status string `json:"status"`
	} `json:"idTokenInfo"`
}

func (c *Charger) authorize(ctx context.Context, conn *ocppj.Conn, token idToken) error {
	if conn == nil {
		return errors.New("the CSMS is offline")
	}
	var response authResponse
	request := struct {
		IDToken idToken `json:"idToken"`
	}{token}
	if err := c.call(ctx, conn, "Authorize", request, &response); err != nil {
		return err
	}
	if response.IDTokenInfo.Status != "Accepted" {
		return fmt.Errorf("the CSMS refused the tag: %s", response.IDTokenInfo.Status)
	}
	return nil
}

func (c *Charger) TapTag(ctx context.Context, place model.Place, tag, tagType string) (string, error) {
	if tagType == "" {
		tagType = model.DefaultTagType
	}
	token := idToken{ID: tag, Type: tagType}
	if err := checkToken(token); err != nil {
		return "", err
	}
	if token.Type == "NoAuthorization" {
		return "", errors.New("NoAuthorization is used by chargers configured to start on plug without a tag")
	}
	return c.startWithTag(ctx, place, token, nil)
}

func (c *Charger) startWithTag(ctx context.Context, place model.Place, token idToken, expected *ev.EV) (string, error) {
	c.mu.Lock()
	k, err := c.outlet(place)
	if err != nil {
		c.mu.Unlock()
		return "", err
	}
	if expected != nil && (expected != k.EV || k.token != nil) {
		c.mu.Unlock()
		return "", errors.New("the EV changed before automatic authorization")
	}
	if k.token != nil {
		defer c.mu.Unlock()
		if *k.token != token {
			return "", errors.New("a different tag has already been accepted")
		}
		c.deauthorize(k, time.Now(), "StopAuthorized", "Local")
		return "stopped", nil
	}
	if !c.admits(k) || c.hasRemoteReservation(k) {
		c.mu.Unlock()
		return "", errors.New("the connector is unavailable")
	}
	if c.sim.Connection != core.Online || c.sim.NetworkDown {
		c.mu.Unlock()
		return "", errors.New("the CSMS is offline")
	}
	conn, attachedEV, tx := c.conn, k.EV, k.tx
	c.mu.Unlock()
	if err := c.authorize(ctx, conn, token); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sim.PoweredOff() || c.sim.NetworkDown || c.conn != conn || k.EV != attachedEV ||
		k.token != nil || k.tx != tx || c.hasRemoteReservation(k) || !c.admits(k) {
		return "", errors.New("the connector changed while authorizing the tag")
	}
	now := time.Now()
	before := facts(k)
	c.setToken(k, &token, nil, now)
	c.transition(k, before, now, "Authorized", "", &token, true)
	c.save(now)
	return "authorized", nil
}

func (c *Charger) StopTransaction(place model.Place) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k, err := c.outlet(place)
	if err != nil {
		return "", err
	}
	if k.tx == nil && k.token == nil {
		return "", errors.New("there is no transaction on this connector")
	}
	c.deauthorize(k, time.Now(), "StopAuthorized", "Local")
	return "stopped", nil
}

func (c *Charger) Unlock(place model.Place) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k, err := c.outlet(place)
	if err != nil {
		return "", err
	}
	status := c.unlockConnector(k)
	if status != "Unlocked" {
		return "", fmt.Errorf("unlock: %s", status)
	}
	return "unlocked", nil
}

func (c *Charger) unlockConnector(k *outlet) string {
	if k.tx != nil && k.AcceptedTag {
		return "OngoingAuthorizedTransaction"
	}
	if k.Fault != nil && k.Fault.Kind == "connector-lock-failure" {
		return "UnlockFailed"
	}
	k.CableLocked = false
	c.save(time.Now())
	return "Unlocked"
}
