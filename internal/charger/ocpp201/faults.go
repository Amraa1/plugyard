package ocpp201

import (
	"fmt"
	"strconv"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

func (c *Charger) Fault(place model.Place, f core.Fault) (string, error) {
	return c.changeFault(place, &f)
}

func (c *Charger) ClearFault(place model.Place) (string, error) {
	return c.changeFault(place, nil)
}

func (c *Charger) FaultEVSE(evse int, f core.Fault) (string, error) {
	return c.changeFault(model.Place{EVSE: evse}, &f)
}

func (c *Charger) ClearEVSEFault(evse int) (string, error) {
	return c.changeFault(model.Place{EVSE: evse}, nil)
}

func (c *Charger) changeFault(place model.Place, f *core.Fault) (string, error) {
	if f != nil {
		normalized, err := NormalizeFault(*f)
		if err != nil {
			return "", err
		}
		f = &normalized
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sim.PoweredOff() {
		return "", core.ErrOff
	}
	name, target, err := c.faultTarget(place)
	if err != nil {
		return "", err
	}
	old := *target
	if f == nil && old == nil {
		return "clear", nil
	}
	now := time.Now()
	for _, connector := range c.sim.Connectors {
		if matches(place, connector.Place) {
			c.advance(c.outlets[connector], now)
		}
	}
	*target = f
	c.reportFault(place, name, now, f, old)
	for _, connector := range c.sim.Connectors {
		k := c.outlets[connector]
		if matches(place, k.Place) {
			c.transition(k, facts(k), now, "AbnormalCondition", faultStopReason(f), nil, false)
		}
	}
	c.save(now)
	if f == nil {
		return "cleared", nil
	}
	return "faulted", nil
}

func (c *Charger) faultTarget(place model.Place) (name string, target **core.Fault, err error) {
	switch {
	case place.EVSE == 0 && place.Connector == 0:
		return "ChargingStation", &c.sim.Device.Fault, nil
	case place.Connector == 0 && c.sim.EVSEs[place.EVSE] != nil:
		group := c.sim.EVSEs[place.EVSE]
		return "EVSE", &group.Fault, nil
	case c.sim.Outlet(place) != nil:
		k := c.sim.Outlet(place)
		return "Connector", &k.Fault, nil
	}
	return "", nil, fmt.Errorf("unknown fault address EVSE %d, connector %d", place.EVSE, place.Connector)
}

func faultStopReason(f *core.Fault) string {
	if f != nil {
		switch f.Kind {
		case "ground-failure":
			return "GroundFault"
		case "over-current":
			return "OvercurrentFault"
		}
	}
	return ""
}

type deviceEvent struct {
	componentVariable
	ID        int       `json:"eventId"`
	Timestamp time.Time `json:"timestamp"`
	Trigger   string    `json:"trigger"`
	Actual    string    `json:"actualValue"`
	TechCode  string    `json:"techCode,omitempty"`
	TechInfo  string    `json:"techInfo,omitempty"`
	Cleared   bool      `json:"cleared,omitempty"`
	Type      string    `json:"eventNotificationType"`
}

type notifyEvent struct {
	GeneratedAt time.Time     `json:"generatedAt"`
	SeqNo       int           `json:"seqNo"`
	Events      []deviceEvent `json:"eventData"`
}

func (c *Charger) reportFault(place model.Place, name string, now time.Time, current, previous *core.Fault) {
	stamp := now.UTC()
	address := model.VariableAddress{Component: name, EVSE: place.EVSE, Connector: place.Connector}
	f := current
	if f == nil {
		f = previous
	}
	code := f.VendorCode
	if code == "" {
		code = f.Kind
	}
	newEvent := func(variable, trigger, actual string) deviceEvent {
		address.Variable = variable
		c.nextEventID++
		return deviceEvent{
			componentVariable: nativeAddress(address), ID: c.nextEventID, Timestamp: stamp,
			Trigger: trigger, Actual: actual, Type: "HardWiredNotification",
		}
	}
	problem := newEvent("Problem", "Alerting", strconv.FormatBool(current != nil))
	problem.TechCode, problem.TechInfo, problem.Cleared = clipped(code, 50), clipped(f.Info, 500), current == nil
	availability := newEvent("AvailabilityState", "Delta", scopeStatus(&c.sim, place))
	c.queueCall("NotifyEvent", &notifyEvent{GeneratedAt: stamp, Events: []deviceEvent{problem, availability}})
}

func clipped(value string, limit int) string {
	n := 0
	for index := range value {
		if n == limit {
			return value[:index]
		}
		n++
	}
	return value
}
