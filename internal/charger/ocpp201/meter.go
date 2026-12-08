package ocpp201

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

const energy = "Energy.Active.Import.Register"

var measurands = []string{energy, "Power.Active.Import", "Power.Offered", "Current.Import", "Current.Offered", "SoC", "Voltage"}

type unitOfMeasure struct {
	Unit string `json:"unit"`
}

type sampledValue struct {
	Value     float64       `json:"value"`
	Context   string        `json:"context"`
	Measurand string        `json:"measurand"`
	Location  string        `json:"location"`
	Unit      unitOfMeasure `json:"unitOfMeasure"`
}

type meterValue struct {
	Timestamp time.Time      `json:"timestamp"`
	Samples   []sampledValue `json:"sampledValue"`
}

func (c *Charger) sample(k *outlet, now time.Time, context, list string) []meterValue {
	var samples []sampledValue
	voltage, phases := c.cfg.Model.Supply()
	if k.offerPhases > 0 {
		phases = k.offerPhases
	}
	for name := range strings.SplitSeq(list, ",") {
		s := sampledValue{Context: context, Measurand: strings.TrimSpace(name), Location: "Outlet"}
		switch s.Measurand {
		case energy:
			s.Value, s.Unit.Unit = k.MeterWh, "Wh"
		case "Power.Active.Import":
			s.Value, s.Unit.Unit = k.PowerW, "W"
		case "Power.Offered":
			s.Value, s.Unit.Unit = k.OfferedW, "W"
		case "Current.Import":
			s.Value, s.Unit.Unit = k.PowerW/voltage/float64(phases), "A"
		case "Current.Offered":
			s.Value, s.Unit.Unit = k.OfferedW/voltage/float64(phases), "A"
		case "Voltage":
			s.Value, s.Unit.Unit = voltage, "V"
		case "SoC":
			if k.EV == nil {
				continue
			}
			s.Value, s.Unit.Unit, s.Location = 100*k.EV.SoC(), "Percent", "EV"
		default:
			continue
		}
		samples = append(samples, s)
	}
	if len(samples) == 0 {
		return nil
	}
	return []meterValue{{Timestamp: now.UTC(), Samples: samples}}
}

type meterRequest struct {
	EVSE int          `json:"evseId"`
	Data []meterValue `json:"meterValue"`
}

func (c *Charger) aligned(now time.Time) {
	interval := c.seconds("alignedMeterInterval")
	if interval <= 0 || c.values["alignedMeterValues"] == "" {
		return
	}
	if c.nextAligned.IsZero() {
		c.nextAligned = now.Truncate(interval).Add(interval)
		return
	}
	if now.Before(c.nextAligned) {
		return
	}
	at := c.nextAligned
	c.nextAligned = now.Truncate(interval).Add(interval)
	c.sendMeterValues(model.Place{}, at, "Sample.Clock")
	for _, connector := range c.sim.Connectors {
		k := c.outlets[connector]
		if k.tx != nil {
			c.record(k, at, "Updated", "MeterValueClock", "", nil)
			c.save(now)
		}
	}
}

func (c *Charger) sendMeterValues(scope model.Place, now time.Time, readingContext string) {
	reading := func(evse int, connector *core.Connector) {
		if data := c.sample(&outlet{Connector: connector}, now, readingContext, c.values["alignedMeterValues"]); len(data) > 0 {
			c.queueCall("MeterValues", meterRequest{EVSE: evse, Data: data})
		}
	}
	if scope.EVSE == 0 {
		total := &core.Connector{}
		for _, k := range c.sim.Connectors {
			total.MeterWh += k.MeterWh
			total.PowerW += k.PowerW
			if k.Delivering {
				total.OfferedW += k.OfferedW
			}
		}
		reading(0, total)
		if readingContext == "Trigger" {
			return
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.sim.EVSEs)) {
		if scope.EVSE != 0 && scope.EVSE != id || (readingContext != "Trigger" && c.busy(model.Place{EVSE: id})) {
			continue
		}
		total := &core.Connector{}
		for _, k := range c.sim.EVSEs[id].Connectors {
			total.MeterWh += k.MeterWh
			total.PowerW += k.PowerW
			total.OfferedW = max(total.OfferedW, k.OfferedW)
			if k.EV != nil {
				total.EV = k.EV
			}
		}
		reading(id, total)
	}
}
