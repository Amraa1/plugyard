package ocpp201

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
	"github.com/Amraa1/plugyard/internal/upload"
)

type setting struct {
	component, variable, kind, initial string
	allowed                            []string
}

var settings = map[string]setting{
	"heartbeatInterval":               {"OCPPCommCtrlr", "HeartbeatInterval", "integer", "300", nil},
	"connectionTimeout":               {"TxCtrlr", "EVConnectionTimeOut", "integer", "60", nil},
	"meterValueSampleInterval":        {"SampledDataCtrlr", "TxUpdatedInterval", "integer", "60", nil},
	"meterValues":                     {"SampledDataCtrlr", "TxUpdatedMeasurands", "MemberList", energy + ",Power.Active.Import", measurands},
	"startMeterValues":                {"SampledDataCtrlr", "TxStartedMeasurands", "MemberList", energy, measurands},
	"stopMeterValues":                 {"SampledDataCtrlr", "TxEndedMeasurands", "MemberList", energy, measurands},
	"alignedMeterInterval":            {"AlignedDataCtrlr", "Interval", "integer", "0", nil},
	"alignedMeterValues":              {"AlignedDataCtrlr", "Measurands", "MemberList", energy, measurands},
	"stopOnInvalidTag":                {"TxCtrlr", "StopTxOnInvalidId", "boolean", "true", nil},
	"txStartPoints":                   {"TxCtrlr", "TxStartPoint", "MemberList", "PowerPathClosed", supportedPoints},
	"txStopPoints":                    {"TxCtrlr", "TxStopPoint", "MemberList", "PowerPathClosed", supportedPoints},
	"authorizeRemoteStart":            {"AuthCtrlr", "AuthorizeRemoteStart", "boolean", "false", nil},
	"transactionMessageRetryInterval": {"OCPPCommCtrlr", "MessageAttemptInterval", "integer", "60", nil},
	"transactionMessageAttempts":      {"OCPPCommCtrlr", "MessageAttempts", "count", "3", nil},
	"limitChangeSignificance":         {"SmartChargingCtrlr", "LimitChangeSignificance", "decimal", "10", nil},
}

func NativeKey(name string) string {
	s, ok := settings[name]
	if !ok {
		return ""
	}
	return s.component + "." + s.variable
}

func SettingName(native string) string {
	for name := range settings {
		if NativeKey(name) == native {
			return name
		}
	}
	return ""
}

func ReadOnlyConfig(string) bool { return false }

func SplitConfiguration(values map[string]string) (map[string]string, map[string]string) {
	canonical, native := make(map[string]string), make(map[string]string)
	for name, value := range values {
		if _, ok := settings[name]; ok || name == "meterSaveInterval" {
			canonical[name] = value
		} else if setting := SettingName(name); setting != "" {
			canonical[setting] = value
		} else {
			native[name] = value
		}
	}
	return canonical, native
}

func baseValues(m *model.Model) map[string]string {
	values := map[string]string{"meterSaveInterval": "5"}
	for name, s := range settings {
		values[name] = s.initial
	}
	for _, v := range m.Variables {
		values[passthroughKey(v.VariableAddress)] = v.Value
	}
	for name, value := range m.Settings {
		if _, ok := values[name]; ok {
			values[name] = value
		}
	}
	return values
}

func CheckSetting(name, value string) error {
	s := settings[name]
	switch s.kind {
	case "decimal":
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return fmt.Errorf("use a finite non-negative percentage")
		}
	case "integer", "count":
		n, err := strconv.ParseInt(value, 10, 32)
		if err != nil || n < 0 || ((s.kind == "count" || name == "heartbeatInterval") && n == 0) {
			return fmt.Errorf("use a supported whole number")
		}
	case "boolean":
		if value != "true" && value != "false" {
			return fmt.Errorf("use true or false")
		}
	case "MemberList":
		if value == "" && name != "txStartPoints" && name != "txStopPoints" {
			return nil
		}
		seen := make(map[string]bool)
		for part := range strings.SplitSeq(value, ",") {
			part = strings.TrimSpace(part)
			if seen[part] || !slices.Contains(s.allowed, part) {
				return fmt.Errorf("use distinct values from %s", strings.Join(s.allowed, ", "))
			}
			seen[part] = true
		}
	}
	return nil
}

func passthroughKey(addr model.VariableAddress) string {
	data, _ := json.Marshal(addr)
	return string(data)
}

func CheckDeviceVariable(m *model.Model, v model.DeviceVariable) error {
	a := v.VariableAddress
	for _, name := range []string{a.Component, a.Variable, a.ComponentInstance, a.VariableInstance} {
		if name != strings.TrimSpace(name) || utf8.RuneCountInString(name) > 50 {
			return fmt.Errorf("use names and instances of at most 50 characters without surrounding spaces")
		}
	}
	if a.Component == "" || a.Variable == "" || utf8.RuneCountInString(v.Value) > 1000 {
		return fmt.Errorf("component and variable names are required and values may be at most 1000 characters")
	}
	if a.EVSE < 0 || a.Connector < 0 || (a.EVSE != 0 && m.EVSE(a.EVSE) == nil) ||
		(a.Connector != 0 && m.NativeConnector(model.Place{EVSE: a.EVSE, Connector: a.Connector}) == nil) {
		return fmt.Errorf("the model has no EVSE %d, connector %d scope", a.EVSE, a.Connector)
	}
	for _, builtin := range deviceEntries(m, nil, baseValues(m), false) {
		if a == builtin.address {
			return fmt.Errorf("%s.%s is a built-in variable", a.Component, a.Variable)
		}
	}
	return nil
}

type variableEntry struct {
	address                        model.VariableAddress
	key, value, kind, unit, values string
	max                            *float64
}

func deviceEntries(m *model.Model, sim *core.Simulation, values map[string]string, passthrough bool) []variableEntry {
	var entries []variableEntry
	if sim == nil {
		temporary := core.NewSimulation(m, 1)
		sim = &temporary
	}
	add := func(name string, place model.Place, variable, value, kind string) {
		entries = append(entries, variableEntry{address: model.VariableAddress{
			Component: name, Variable: variable, EVSE: place.EVSE, Connector: place.Connector,
		}, value: value, kind: kind})
	}
	physical := func(name string, place model.Place, unavailable bool, fault *core.Fault) {
		status := scopeStatus(sim, place)
		add(name, place, "AvailabilityState", status, "OptionList")
		entries[len(entries)-1].values = strings.Join(Statuses, ",")
		add(name, place, "Problem", strconv.FormatBool(fault != nil), "boolean")
		add(name, place, "Available", "true", "boolean")
		add(name, place, "Enabled", strconv.FormatBool(!unavailable), "boolean")
		add(name, place, "Active", strconv.FormatBool(status == "Occupied"), "boolean")
	}
	physical("ChargingStation", model.Place{}, sim.Device.Inoperative, sim.Device.Fault)
	protocols := strings.ToUpper(strings.Join(upload.Schemes, ","))
	add("OCPPCommCtrlr", model.Place{}, "FileTransferProtocols", protocols, "MemberList")
	entries[len(entries)-1].values = protocols
	add("SmartChargingCtrlr", model.Place{}, "Available", "true", "boolean")
	add("SmartChargingCtrlr", model.Place{}, "ProfileStackLevel", strconv.Itoa(maxStack), "integer")
	add("SmartChargingCtrlr", model.Place{}, "RateUnit", "A,W", "MemberList")
	entries[len(entries)-1].values = "A,W"
	add("SmartChargingCtrlr", model.Place{}, "PeriodsPerSchedule", strconv.Itoa(maxPeriods), "integer")
	add("SmartChargingCtrlr", model.Place{}, "Entries", strconv.Itoa(len(sim.Profiles)), "integer")
	entries[len(entries)-1].address.VariableInstance = "ChargingProfiles"
	entries[len(entries)-1].max = new(float64(maxProfiles))
	_, phases := m.Supply()
	for _, id := range slices.Sorted(maps.Keys(sim.EVSEs)) {
		group := sim.EVSEs[id]
		place := model.Place{EVSE: id}
		physical("EVSE", place, sim.Device.Inoperative || group.Inoperative, group.Fault)
		add("EVSE", place, "AllowReset", "true", "boolean")
		add("EVSE", place, "SupplyPhases", strconv.Itoa(phases), "integer")
		for _, k := range group.Connectors {
			physical("Connector", k.Place, sim.Device.Inoperative || group.Inoperative || k.Inoperative, k.Fault)
			if connector := m.NativeConnector(k.Place); connector != nil {
				add("Connector", k.Place, "ConnectorType", connectorType(connector.Type), "string")
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(settings)) {
		s := settings[name]
		e := variableEntry{
			address: model.VariableAddress{Component: s.component, Variable: s.variable},
			key:     name, value: values[name], kind: s.kind, values: strings.Join(s.allowed, ","),
		}
		switch e.kind {
		case "integer":
			e.unit = "s"
		case "count":
			e.kind = "integer"
		case "decimal":
			e.unit = "Percent"
		}
		entries = append(entries, e)
	}
	if passthrough {
		for _, v := range m.Variables {
			key := passthroughKey(v.VariableAddress)
			entries = append(entries, variableEntry{address: v.VariableAddress, key: key, value: values[key], kind: "string"})
		}
	}
	return entries
}

func connectorType(name string) string {
	switch strings.ToLower(name) {
	case "ccs1", "cccs1":
		return "cCCS1"
	case "ccs2", "cccs2":
		return "cCCS2"
	case "chademo", "cg105":
		return "cG105"
	case "nacs", "tesla", "ctesla":
		return "cTesla"
	case "type1", "j1772", "ctype1":
		return "cType1"
	case "ctype2":
		return "cType2"
	case "type2", "stype2":
		return "sType2"
	case "type3", "stype3":
		return "sType3"
	case "schuko", "scee-7-7":
		return "sCEE-7-7"
	default:
		return "Unknown"
	}
}

func Configuration(m *model.Model, s *core.State) []core.ConfigKey {
	values := baseValues(m)
	if s != nil {
		maps.Copy(values, s.Settings)
		r, _ := decodeRecovery(s)
		maps.Copy(values, r.Overrides)
	}
	sim := core.NewSimulation(m, 1)
	if s != nil {
		restoreFacts(&sim, m, s)
		if s.Adapter != nil && s.Adapter.Version == Protocol.Version {
			sim.Profiles = s.Profiles
		}
	}
	var result []core.ConfigKey
	for _, v := range deviceEntries(m, &sim, values, true) {
		name := v.address.Component + "." + v.address.Variable
		if v.address.ComponentInstance != "" || v.address.VariableInstance != "" || v.address.EVSE != 0 {
			name = fmt.Sprintf("%s[%d/%d;%s/%s]", name, v.address.EVSE, v.address.Connector, v.address.ComponentInstance, v.address.VariableInstance)
		}
		result = append(result, core.ConfigKey{Key: name, Value: v.value, Readonly: v.key == ""})
	}
	return result
}

type component struct {
	Name     string       `json:"name"`
	Instance string       `json:"instance,omitempty"`
	EVSE     *evseAddress `json:"evse,omitempty"`
}

type variable struct {
	Name     string `json:"name"`
	Instance string `json:"instance,omitempty"`
}

type componentVariable struct {
	Component component `json:"component"`
	Variable  *variable `json:"variable,omitempty"`
}

func nativeAddress(addr model.VariableAddress) componentVariable {
	c := component{Name: addr.Component, Instance: addr.ComponentInstance}
	if addr.EVSE != 0 {
		c.EVSE = &evseAddress{ID: addr.EVSE, Connector: addr.Connector}
	}
	return componentVariable{c, &variable{Name: addr.Variable, Instance: addr.VariableInstance}}
}

func (v componentVariable) address() model.VariableAddress {
	a := model.VariableAddress{Component: v.Component.Name, ComponentInstance: v.Component.Instance}
	if v.Component.EVSE != nil {
		a.EVSE, a.Connector = v.Component.EVSE.ID, v.Component.EVSE.Connector
	}
	if v.Variable != nil {
		a.Variable, a.VariableInstance = v.Variable.Name, v.Variable.Instance
	}
	return a
}

type variableRequest struct {
	componentVariable
	Attribute string  `json:"attributeType,omitempty"`
	Value     *string `json:"attributeValue,omitempty"`
}

type variableResult struct {
	componentVariable
	Attribute string  `json:"attributeType,omitempty"`
	Status    string  `json:"attributeStatus"`
	Value     *string `json:"attributeValue,omitempty"`
}

func (c *Charger) variables(items []variableRequest, write bool) ([]variableResult, *ocppj.CallError) {
	if len(items) == 0 {
		return nil, constraint("the variable list cannot be empty")
	}
	for _, item := range items {
		if item.Component.Name == "" || item.Variable == nil || item.Variable.Name == "" || (write && item.Value == nil) {
			return nil, constraint("component and variable names and any new value are required")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entries := deviceEntries(c.cfg.Model, &c.sim, c.values, true)
	results := make([]variableResult, 0, len(items))
	changed := false
	for _, item := range items {
		a := item.address()
		res := variableResult{componentVariable: item.componentVariable, Attribute: item.Attribute, Status: "UnknownComponent"}
		for _, entry := range entries {
			addr := entry.address
			if a.Component == addr.Component && a.ComponentInstance == addr.ComponentInstance && a.EVSE == addr.EVSE && a.Connector == addr.Connector {
				res.Status = "UnknownVariable"
			}
			if addr != a {
				continue
			}
			switch {
			case item.Attribute != "" && item.Attribute != "Actual":
				res.Status = "NotSupportedAttributeType"
			case !write:
				res.Status, res.Value = "Accepted", &entry.value
			case entry.key == "" || utf8.RuneCountInString(*item.Value) > 1000 || CheckSetting(entry.key, *item.Value) != nil:
				res.Status = "Rejected"
			default:
				res.Status = "Accepted"
				c.values[entry.key], c.overrides[entry.key] = *item.Value, *item.Value
				c.settingChanged(entry.key, time.Now())
				changed = true
			}
			break
		}
		results = append(results, res)
	}
	if changed {
		c.save(time.Now())
	}
	return results, nil
}

func (c *Charger) settingChanged(key string, now time.Time) {
	switch key {
	case "heartbeatInterval":
		c.heartbeat = c.seconds(key)
		signal(c.heartbeats)
	case "meterValueSampleInterval":
		for _, k := range c.outlets {
			if k.tx != nil {
				k.tx.NextMeter = now.Add(c.seconds(key))
			}
		}
	case "alignedMeterInterval":
		c.nextAligned = time.Time{}
	}
}

type reportAttribute struct {
	Type       string `json:"type"`
	Value      string `json:"value"`
	Mutability string `json:"mutability"`
	Persistent bool   `json:"persistent"`
}

type characteristics struct {
	Kind               string   `json:"dataType"`
	Unit               string   `json:"unit,omitempty"`
	Values             string   `json:"valuesList,omitempty"`
	Max                *float64 `json:"maxLimit,omitempty"`
	SupportsMonitoring bool     `json:"supportsMonitoring"`
}

type reportData struct {
	componentVariable
	Attributes []reportAttribute `json:"variableAttribute"`
	Details    characteristics   `json:"variableCharacteristics"`
}

type notifyReport struct {
	RequestID   int          `json:"requestId"`
	GeneratedAt time.Time    `json:"generatedAt"`
	SeqNo       int          `json:"seqNo"`
	TBC         bool         `json:"tbc,omitempty"`
	Data        []reportData `json:"reportData"`
}

type reportRequest struct {
	ID        *int                `json:"requestId"`
	Base      string              `json:"reportBase"`
	Criteria  []string            `json:"componentCriteria"`
	Selectors []componentVariable `json:"componentVariable"`
}

func (c *Charger) report(ctx context.Context, req reportRequest, base bool) (any, *ocppj.CallError) {
	if req.ID == nil || *req.ID < 0 {
		return nil, constraint("requestId must be a non-negative integer")
	}
	if base && !slices.Contains([]string{"FullInventory", "ConfigurationInventory", "SummaryInventory"}, req.Base) {
		return answerStatus("NotSupported"), nil
	}
	for _, crit := range req.Criteria {
		if !slices.Contains([]string{"Active", "Available", "Enabled", "Problem"}, crit) {
			return answerStatus("NotSupported"), nil
		}
	}
	c.mu.Lock()
	entries := deviceEntries(c.cfg.Model, &c.sim, c.values, true)
	conn := c.conn
	c.mu.Unlock()
	var rows []reportData
	for _, entry := range entries {
		if req.Base == "ConfigurationInventory" && entry.key == "" ||
			req.Base == "SummaryInventory" && entry.address.Variable != "AvailabilityState" &&
				(entry.address.Variable != "Problem" || entry.value != "true") {
			continue
		}
		if !reportMatches(entry, req, entries) {
			continue
		}
		attr := reportAttribute{Type: "Actual", Value: entry.value, Mutability: "ReadOnly"}
		if entry.key != "" {
			attr.Mutability, attr.Persistent = "ReadWrite", true
		}
		rows = append(rows, reportData{nativeAddress(entry.address), []reportAttribute{attr},
			characteristics{Kind: entry.kind, Unit: entry.unit, Values: entry.values, Max: entry.max}})
	}
	if len(rows) == 0 {
		return answerStatus("EmptyResultSet"), nil
	}
	return ocppj.Reply{Payload: answerStatus("Accepted"), After: func() {
		now, seq := time.Now().UTC(), 0
		for chunk := range slices.Chunk(rows, 20) {
			if conn == nil {
				return
			}
			if err := c.call(ctx, conn, "NotifyReport", notifyReport{*req.ID, now, seq, (seq+1)*20 < len(rows), chunk}, nil); err != nil {
				c.event("could not send device report %d: %v", *req.ID, err)
				return
			}
			seq++
		}
	}}, nil
}

func reportMatches(entry variableEntry, req reportRequest, entries []variableEntry) bool {
	a := entry.address
	selectorMatches := func(sel componentVariable) bool {
		b := sel.address()
		return a.Component == b.Component && (b.ComponentInstance == "" || a.ComponentInstance == b.ComponentInstance) &&
			(sel.Component.EVSE == nil || (a.EVSE == b.EVSE && (b.Connector == 0 || a.Connector == b.Connector))) &&
			(sel.Variable == nil || (a.Variable == b.Variable && (b.VariableInstance == "" || a.VariableInstance == b.VariableInstance)))
	}
	if len(req.Selectors) > 0 && !slices.ContainsFunc(req.Selectors, selectorMatches) {
		return false
	}
	if len(req.Criteria) == 0 {
		return true
	}
	for _, e := range entries {
		b := e.address
		if a.Component != b.Component || a.EVSE != b.EVSE || a.Connector != b.Connector || a.ComponentInstance != b.ComponentInstance {
			continue
		}
		if e.value == "true" && slices.Contains(req.Criteria, b.Variable) {
			return true
		}
	}
	return false
}
