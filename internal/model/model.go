// Package model reads Chargerfiles. A Chargerfile declares one model: a kind
// of charger that many chargers can be instantiated from.
package model

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/model/definition"
	"go.yaml.in/yaml/v3"
)

type (
	Model     = definition.Model
	EVSE      = definition.EVSE
	Connector = definition.Connector
	Place     = definition.Place
	Power     = definition.Power
)

const (
	DefaultTagType  = definition.DefaultTagType
	OnEvFullStop    = definition.OnEvFullStop
	OnEvFullSuspend = definition.OnEvFullSuspend
	StartOnTap      = definition.StartOnTap
	StartOnPlug     = definition.StartOnPlug
	OCPP16          = definition.OCPP16
	DefaultVoltage  = definition.DefaultVoltage
	DefaultPhases   = definition.DefaultPhases
)

var TagTypes = definition.TagTypes

func TagType(value string) (string, error) { return definition.TagType(value) }

func ParsePower(value string) (Power, error) { return definition.ParsePower(value) }

// file mirrors the YAML layout of a Chargerfile.
type file struct {
	Vendor     string          `yaml:"vendor"`
	Model      string          `yaml:"model"`
	Firmware   string          `yaml:"firmware"`
	EVSEs      []fileEVSE      `yaml:"evses"`
	Connectors []fileConnector `yaml:"connectors"`
	Config     yaml.Node       `yaml:"config"`
	Settings   map[string]any  `yaml:"settings"`
	OCPPConfig yaml.Node       `yaml:"ocppConfig"`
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

	protocol, ok := charger.Protocol(f.OCPP)
	if !ok {
		problem("ocpp is %q, want one of %s", f.OCPP, strings.Join(charger.ProtocolVersions(), ", "))
	}
	m.OCPP = protocol.Version

	m.Voltage, m.Phases = DefaultVoltage, DefaultPhases
	if f.Voltage != nil {
		if m.Voltage = *f.Voltage; m.Voltage <= 0 || math.IsNaN(m.Voltage) || math.IsInf(m.Voltage, 0) {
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
		case max > 0 && textLength(m, value) > max:
			problem("%s is longer than the %d characters OCPP %s allows", field, max, protocol.Version)
		}
	}
	requireText("vendor", m.Vendor, protocol.VendorLength)
	requireText("model", m.Name, protocol.ModelLength)
	requireText("firmware", m.Firmware, protocol.FirmwareLength)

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
	m.Link()

	if f.Config.Kind != 0 {
		problem("config: use settings for plugyard settings and ocppConfig for native configuration keys")
	}
	var configErr error
	var native map[string]any
	if f.OCPPConfig.Kind != 0 {
		if m.OCPPVersion() == definition.OCPP201 {
			m.Variables, configErr = parseDeviceVariables(m, &f.OCPPConfig)
		} else {
			configErr = f.OCPPConfig.Decode(&native)
		}
		if configErr != nil {
			problem("ocppConfig: %v", configErr)
		}
	}
	m, configErr = WithConfiguration(m, f.Settings, native)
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

	if m.OCPPVersion() == OCPP16 && m.StartOn == StartOnPlug && m.StartTag == "" {
		problem("startTag is required when startOn is %q", StartOnPlug)
	}
	if protocol.TagLength > 0 && textLength(m, m.StartTag) > protocol.TagLength {
		problem("startTag is longer than the %d characters OCPP %s allows", protocol.TagLength, protocol.Version)
	}

	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	return m, nil
}

func textLength(m *Model, value string) int {
	if m.OCPPVersion() == definition.OCPP201 {
		return utf8.RuneCountInString(value)
	}
	return len(value)
}

func parseDeviceVariables(m *Model, config *yaml.Node) ([]definition.DeviceVariable, error) {
	var entries []struct {
		definition.VariableAddress `yaml:",inline"`
		Value                      *string `yaml:"value"`
	}
	data, err := yaml.Marshal(config)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&entries); err != nil {
		return nil, err
	}
	var result []definition.DeviceVariable
	var problems []error
	seen := make(map[definition.VariableAddress]bool)
	for i, entry := range entries {
		a := entry.VariableAddress
		switch {
		case entry.Value == nil:
			problems = append(problems, fmt.Errorf("entry %d requires a value", i+1))
		case seen[a]:
			problems = append(problems, fmt.Errorf("entry %d duplicates %s.%s", i+1, a.Component, a.Variable))
		default:
			v := definition.DeviceVariable{VariableAddress: a, Value: *entry.Value}
			if err := charger.CheckDeviceVariable(m, v); err != nil {
				problems = append(problems, fmt.Errorf("entry %d: %w", i+1, err))
				continue
			}
			seen[a] = true
			result = append(result, v)
		}
	}
	return result, errors.Join(problems...)
}
