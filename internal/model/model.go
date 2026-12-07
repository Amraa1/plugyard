// Package model reads Chargerfiles. A Chargerfile declares one model: a kind
// of charger that many chargers can be instantiated from.
package model

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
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

// Field length limits that OCPP 1.6 places on BootNotification.
const (
	maxVendorLen   = 20
	maxModelLen    = 20
	maxFirmwareLen = 50
	maxIDTagLen    = 20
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
	// Connectors lists every connector of every EVSE, in order, as OCPP 1.6
	// numbers them: from 1 across the whole charger.
	Connectors []Connector
	// Config is read from saved models created before settings existed.
	Config     map[string]string `json:",omitempty"`
	Settings   map[string]string `json:"settings,omitempty"`
	OCPPConfig map[string]string `json:"ocppConfig,omitempty"`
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

// OCPP16 is the one OCPP version a charger can speak for now, and the
// default. It is OCPP 1.6 with JSON over WebSocket, also written 1.6J.
const OCPP16 = "1.6"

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

// NativeConnector finds the OCPP 1.6 connector for a core address.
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

// link numbers the connectors of the EVSEs and lists them in Connectors.
func (m *Model) link() {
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
		if err != nil || value <= 0 {
			break
		}
		return Power(value * u.factor), nil
	}
	return 0, fmt.Errorf("invalid power %q: want a positive number with a unit, such as 50kW", s)
}

// file mirrors the YAML layout of a Chargerfile.
type file struct {
	Vendor     string          `yaml:"vendor"`
	Model      string          `yaml:"model"`
	Firmware   string          `yaml:"firmware"`
	EVSEs      []fileEVSE      `yaml:"evses"`
	Connectors []fileConnector `yaml:"connectors"`
	Config     yaml.Node       `yaml:"config"`
	Settings   map[string]any  `yaml:"settings"`
	OCPPConfig map[string]any  `yaml:"ocppConfig"`
	OnEvFull   string          `yaml:"onEvFull"`
	StartOn    string          `yaml:"startOn"`
	StartTag   string          `yaml:"startTag"`
	// DataTransfer lists vendor IDs.
	DataTransfer []string `yaml:"dataTransfer"`
	OCPP         string   `yaml:"ocpp"`
	Voltage      *float64 `yaml:"voltage"`
	Phases       *int     `yaml:"phases"`
}

// fileConnector is an entry of the connectors shorthand, which declares an
// EVSE with one connector.
type fileConnector struct {
	ID       int    `yaml:"id"`
	Type     string `yaml:"type"`
	MaxPower string `yaml:"maxPower"`
}

type fileEVSE struct {
	ID         int                 `yaml:"id"`
	MaxPower   string              `yaml:"maxPower"`
	Connectors []fileEVSEConnector `yaml:"connectors"`
}

type fileEVSEConnector struct {
	ID   *int   `yaml:"id"`
	Type string `yaml:"type"`
}

// Load reads and validates the Chargerfile at path.
func Load(path string) (*Model, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// Parse reads and validates the contents of a Chargerfile. When the file has
// several problems, the returned error lists all of them.
func Parse(data []byte) (*Model, error) {
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file is empty")
		}
		return nil, err
	}

	var problems []error
	problem := func(format string, args ...any) {
		problems = append(problems, fmt.Errorf(format, args...))
	}

	m := &Model{
		Vendor:   strings.TrimSpace(f.Vendor),
		Name:     strings.TrimSpace(f.Model),
		Firmware: strings.TrimSpace(f.Firmware),
		OnEvFull: f.OnEvFull,
		StartOn:  f.StartOn,
		StartTag: f.StartTag,
	}
	for i, vendor := range f.DataTransfer {
		if vendor = strings.TrimSpace(vendor); vendor == "" {
			problem("dataTransfer[%d]: the vendor ID is empty", i)
		} else {
			m.DataTransfer = append(m.DataTransfer, vendor)
		}
	}

	switch strings.ToUpper(strings.TrimSpace(f.OCPP)) {
	case "", "1.6", "1.6J":
		m.OCPP = OCPP16
	default:
		problem("ocpp is %q, want %s: it is the only OCPP version plugyard speaks for now", f.OCPP, OCPP16)
	}

	m.Voltage, m.Phases = DefaultVoltage, DefaultPhases
	if f.Voltage != nil {
		if m.Voltage = *f.Voltage; m.Voltage <= 0 {
			problem("voltage is %v, want a number of volts above zero, such as 230", *f.Voltage)
		}
	}
	if f.Phases != nil {
		if m.Phases = *f.Phases; m.Phases < 1 || m.Phases > 3 {
			problem("phases is %d, want 1, 2 or 3", *f.Phases)
		}
	}

	requireText := func(field, value string, max int) {
		switch {
		case value == "":
			problem("%s is required", field)
		case len(value) > max:
			problem("%s is longer than the %d characters OCPP 1.6 allows", field, max)
		}
	}
	requireText("vendor", m.Vendor, maxVendorLen)
	requireText("model", m.Name, maxModelLen)
	requireText("firmware", m.Firmware, maxFirmwareLen)

	maxPower := func(at, text string) Power {
		power, err := ParsePower(text)
		switch {
		case text == "":
			problem("%s: maxPower is required", at)
		case err != nil:
			problem("%s: maxPower: %v", at, err)
		}
		return power
	}
	switch {
	case f.EVSEs != nil && f.Connectors != nil:
		problem("evses and connectors: give one of them; connectors is a shorthand for EVSEs with one connector each")
	case len(f.EVSEs) == 0 && len(f.Connectors) == 0:
		problem("evses: at least one EVSE is required (or connectors, for EVSEs with one connector each)")
	}
	for i, fc := range f.Connectors {
		at := fmt.Sprintf("connectors[%d]", i)
		if fc.ID != i+1 {
			problem("%s: id is %d, want %d (connectors are numbered from 1 in order)", at, fc.ID, i+1)
		}
		if strings.TrimSpace(fc.Type) == "" {
			problem("%s: type is required", at)
		}
		m.EVSEs = append(m.EVSEs, EVSE{
			ID:         i + 1,
			MaxPower:   maxPower(at, fc.MaxPower),
			Connectors: []Connector{{Type: strings.TrimSpace(fc.Type)}},
		})
	}
	for i, fe := range f.EVSEs {
		at := fmt.Sprintf("evses[%d]", i)
		if fe.ID != i+1 {
			problem("%s: id is %d, want %d (EVSEs are numbered from 1 in order)", at, fe.ID, i+1)
		}
		e := EVSE{ID: i + 1, MaxPower: maxPower(at, fe.MaxPower)}
		if len(fe.Connectors) == 0 {
			problem("%s: connectors: at least one connector is required", at)
		}
		for j, fc := range fe.Connectors {
			cat := fmt.Sprintf("%s.connectors[%d]", at, j)
			if fc.ID != nil && *fc.ID != j+1 {
				problem("%s: id is %d, want %d (the connectors of an EVSE are numbered from 1 in order)", cat, *fc.ID, j+1)
			}
			if strings.TrimSpace(fc.Type) == "" {
				problem("%s: type is required", cat)
			}
			e.Connectors = append(e.Connectors, Connector{Type: strings.TrimSpace(fc.Type)})
		}
		m.EVSEs = append(m.EVSEs, e)
	}
	m.link()

	if f.Config.Kind != 0 {
		problem("config: use settings for plugyard settings and ocppConfig for native configuration keys")
	}
	var configErr error
	m, configErr = m.WithConfiguration(f.Settings, f.OCPPConfig)
	if configErr != nil {
		problems = append(problems, configErr)
	}

	switch m.OnEvFull {
	case "":
		m.OnEvFull = OnEvFullStop
	case OnEvFullStop, OnEvFullSuspend:
	default:
		problem("onEvFull is %q, want %q or %q", m.OnEvFull, OnEvFullStop, OnEvFullSuspend)
	}

	switch m.StartOn {
	case "":
		m.StartOn = StartOnTap
	case StartOnTap, StartOnPlug:
	default:
		problem("startOn is %q, want %q or %q", m.StartOn, StartOnTap, StartOnPlug)
	}

	if m.StartOn == StartOnPlug && m.StartTag == "" {
		problem("startTag is required when startOn is %q", StartOnPlug)
	}
	if len(m.StartTag) > maxIDTagLen {
		problem("startTag is longer than the %d characters OCPP 1.6 allows", maxIDTagLen)
	}

	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	return m, nil
}
