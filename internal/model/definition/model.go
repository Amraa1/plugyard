// Package definition holds the charger model shared by file readers and adapters.
package definition

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// DefaultTagType is used when the caller supplies no type.
const DefaultTagType = "ISO14443"

// TagTypes are the plugyard tag types. An omitted type means ISO14443.
var TagTypes = []string{"Central", "DirectPayment", "eMAID", "EVCCID", "ISO14443", "ISO15693", "KeyCode", "Local", "MacAddress", "NoAuthorization", "VIN"}

func TagType(value string) (string, error) {
	if value == "" {
		return DefaultTagType, nil
	}
	for _, name := range TagTypes {
		if value == name {
			return name, nil
		}
	}
	return "", fmt.Errorf("unknown tag type %q: use %s", value, strings.Join(TagTypes, ", "))
}

// Behavior settings accepted in a Chargerfile.
const (
	OnEvFullStop    = "stop"
	OnEvFullSuspend = "suspend"

	StartOnTap  = "tap"
	StartOnPlug = "plug"
)

// Model is a kind of charger, as declared by one Chargerfile.
type Model struct {
	Vendor   string
	Name     string
	Firmware string
	// OCPP is the OCPP version the charger speaks. Empty means the default.
	OCPP string
	// EVSEs are the charger's EVSEs, numbered from 1, each with its
	// connectors.
	EVSEs []EVSE
	// Connectors lists every connector of every EVSE, in order.
	Connectors []Connector
	// Config is read from saved models created before settings existed.
	Config     map[string]string `json:",omitempty"`
	Settings   map[string]string `json:"settings,omitempty"`
	OCPPConfig map[string]string `json:"ocppConfig,omitempty"`
	Variables  []DeviceVariable  `json:"ocppVariables,omitempty"`
	OnEvFull   string            // OnEvFullStop or OnEvFullSuspend
	StartOn    string            // StartOnTap or StartOnPlug
	StartTag   string            // tag used when StartOn is StartOnPlug
	// DataTransfer lists the vendor IDs whose DataTransfer requests from the
	// CSMS the charger accepts.
	DataTransfer []string
	// Voltage and Phases turn a limit a charging profile gives in amps into
	// power: amps x Voltage x Phases. Zero means the default.
	Voltage float64
	Phases  int
}

type VariableAddress struct {
	Component         string `json:"component" yaml:"component"`
	Variable          string `json:"variable" yaml:"variable"`
	EVSE              int    `json:"evse,omitempty" yaml:"evse"`
	Connector         int    `json:"connector,omitempty" yaml:"connector"`
	ComponentInstance string `json:"componentInstance,omitempty" yaml:"componentInstance"`
	VariableInstance  string `json:"variableInstance,omitempty" yaml:"variableInstance"`
}

type DeviceVariable struct {
	VariableAddress
	Value string `json:"value"`
}

const (
	OCPP16  = "1.6" // default, also written 1.6J
	OCPP201 = "2.0.1"
)

// OCPPVersion returns the OCPP version the charger speaks.
func (m *Model) OCPPVersion() string {
	if m.OCPP == "" {
		return OCPP16
	}
	return m.OCPP
}

// The electrical supply assumed when a Chargerfile does not say.
const (
	DefaultVoltage = 230
	DefaultPhases  = 3
)

// Supply returns the voltage and the number of phases of the charger's
// supply.
func (m *Model) Supply() (voltage float64, phases int) {
	voltage, phases = m.Voltage, m.Phases
	if voltage <= 0 {
		voltage = DefaultVoltage
	}
	if phases <= 0 {
		phases = DefaultPhases
	}
	return voltage, phases
}

// EVSE is a part of a charger that charges one EV at a time, through one
// of its connectors.
type EVSE struct {
	ID       int
	MaxPower Power
	// Connectors are the EVSE's connectors, in order.
	Connectors []Connector
}

// Connector is an outlet of an EVSE.
type Connector struct {
	// ID is the connector's number across the whole charger, from 1, as OCPP
	// 1.6 numbers connectors.
	ID int
	// EVSE is the number of the EVSE the connector belongs to, and InEVSE
	// its number within that EVSE, from 1.
	EVSE   int
	InEVSE int
	Type   string
	// MaxPower is the most power the connector's EVSE delivers.
	MaxPower Power
}

// EVSE returns the EVSE with the given number, or nil.
func (m *Model) EVSE(id int) *EVSE {
	if id < 1 || id > len(m.EVSEs) {
		return nil
	}
	return &m.EVSEs[id-1]
}

// Connector returns the connector with the given number across the whole
// charger, or nil.
func (m *Model) Connector(id int) *Connector {
	if id < 1 || id > len(m.Connectors) {
		return nil
	}
	return &m.Connectors[id-1]
}

// Place is a connector's address within the charger.
type Place struct {
	EVSE      int `json:"evse,omitempty"`
	Connector int `json:"connector,omitempty"`
}

func (mc Connector) Place() Place {
	if mc.EVSE == 0 {
		return Place{EVSE: mc.ID, Connector: 1}
	}
	return Place{EVSE: mc.EVSE, Connector: mc.InEVSE}
}

// NativeConnector finds the connector for a core address.
func (m *Model) NativeConnector(place Place) *Connector {
	for i := range m.Connectors {
		mc := &m.Connectors[i]
		if mc.Place() == place {
			return mc
		}
	}
	return nil
}

// Upgrade fills in the EVSEs of a model saved before models had them, when
// every connector was an EVSE of its own. It does nothing to a model that
// has EVSEs.
func (m *Model) Upgrade() {
	if len(m.EVSEs) > 0 {
		return
	}
	for i := range m.Connectors {
		mc := &m.Connectors[i]
		mc.EVSE, mc.InEVSE = mc.ID, 1
		m.EVSEs = append(m.EVSEs, EVSE{ID: mc.ID, MaxPower: mc.MaxPower, Connectors: []Connector{*mc}})
	}
}

// Link numbers the connectors of the EVSEs and lists them in Connectors.
func (m *Model) Link() {
	m.Connectors = nil
	for i := range m.EVSEs {
		e := &m.EVSEs[i]
		for j := range e.Connectors {
			mc := &e.Connectors[j]
			mc.ID, mc.EVSE, mc.InEVSE, mc.MaxPower = len(m.Connectors)+1, e.ID, j+1, e.MaxPower
			m.Connectors = append(m.Connectors, *mc)
		}
	}
}

// Power is an amount of electrical power in watts.
type Power float64

func (p Power) String() string {
	switch {
	case p >= 1e6:
		return strconv.FormatFloat(float64(p)/1e6, 'f', -1, 64) + "MW"
	case p >= 1e3:
		return strconv.FormatFloat(float64(p)/1e3, 'f', -1, 64) + "kW"
	default:
		return strconv.FormatFloat(float64(p), 'f', -1, 64) + "W"
	}
}

// ParsePower reads a power value such as "50kW", "7.4 kW" or "3600W".
func ParsePower(s string) (Power, error) {
	text := strings.TrimSpace(s)
	lower := strings.ToLower(text)

	// Longest suffixes first, so that "kw" is not read as "w".
	units := []struct {
		suffix string
		factor float64
	}{{"mw", 1e6}, {"kw", 1e3}, {"w", 1}}

	for _, u := range units {
		number, ok := strings.CutSuffix(lower, u.suffix)
		if !ok {
			continue
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		watts := value * u.factor
		if err != nil || watts <= 0 || math.IsNaN(watts) || math.IsInf(watts, 0) {
			break
		}
		return Power(watts), nil
	}
	return 0, fmt.Errorf("invalid power %q: want a positive number with a unit, such as 50kW", s)
}
