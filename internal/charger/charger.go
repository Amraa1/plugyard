// Package charger exposes chargers to sites, scenarios, and control interfaces.
package charger

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/charger/ocpp16"
	"github.com/Amraa1/plugyard/internal/charger/ocpp201"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

type (
	Config               = core.Config
	CSMS                 = core.CSMS
	Timing               = core.Timing
	Entry                = core.Entry
	EntryKind            = core.EntryKind
	Snapshot             = core.Snapshot
	ConnectorSnapshot    = core.ConnectorSnapshot
	ConnectorOCPP        = core.ConnectorOCPP
	ChargerOCPP          = core.ChargerOCPP
	State                = core.State
	ConnectorState       = core.ConnectorState
	TxState              = core.TxState
	Fault                = core.Fault
	Declared             = core.Declared
	DeclaredConnector    = core.DeclaredConnector
	DeclaredEV           = core.DeclaredEV
	ConfigKey            = core.ConfigKey
	AuthorizationReading = core.AuthorizationReading
)

const (
	Connecting      = core.Connecting
	Online          = core.Online
	Offline         = core.Offline
	Stopped         = core.Stopped
	Event           = core.Event
	MessageSent     = core.MessageSent
	MessageReceived = core.MessageReceived
	FailDownload    = core.FailDownload
	FailInstall     = core.FailInstall
	FailUpload      = core.FailUpload
)

var (
	EVSEStates = core.EVSEStates
	Failures   = core.Failures
)

func FaultKinds() string { return core.FaultKinds() }

func NormalizeFault(fault Fault) (Fault, error) {
	return adapters[(&model.Model{}).OCPPVersion()].normalizeFault(fault)
}

func CheckDeclared(m *model.Model, declared *Declared) []error {
	return declared.Check(m, adapters[m.OCPPVersion()].normalizeFault)
}

type Charger struct{ core.Runtime }

// New selects a charger runtime using the model's protocol version.
func New(cfg Config) (*Charger, error) {
	if cfg.Model == nil {
		return nil, errors.New("the charger has no model")
	}
	a, ok := adapters[cfg.Model.OCPPVersion()]
	if !ok {
		return nil, fmt.Errorf("unsupported OCPP version %q", cfg.Model.OCPPVersion())
	}
	if cfg.Restore != nil && cfg.Restore.Firmware != InstalledFirmware(cfg.Restore) {
		saved := *cfg.Restore
		saved.Firmware = ""
		cfg.Restore = &saved
	}
	runtime, err := a.new(cfg)
	if err != nil {
		return nil, err
	}
	return &Charger{Runtime: runtime}, nil
}

// InstalledFirmware reads the saved override. Before the 2.0.1 adapter
// supported updates, it saved the model firmware in the same field.
func InstalledFirmware(st *State) string {
	if st == nil || (st.Adapter != nil && st.Adapter.Version == model.OCPP201 && !st.FirmwareInstalled) {
		return ""
	}
	return st.Firmware
}

// SavedSnapshot projects a stopped charger's facts through its selected adapter.
func SavedSnapshot(st *State, id string, m *model.Model, declared *Declared) Snapshot {
	return adapters[m.OCPPVersion()].snapshot(st, id, m, declared)
}

func ConnectorReading(s Snapshot, evse, connector int) (ConnectorSnapshot, error) {
	if evse != 0 || connector == 0 {
		return s.At(evse, connector)
	}
	if a, ok := adapters[s.OCPP.Version]; ok {
		return a.nativeReading(s, connector)
	}
	return ConnectorSnapshot{}, fmt.Errorf("unsupported OCPP version %q", s.OCPP.Version)
}

func Configuration(m *model.Model, st *State) []ConfigKey {
	return adapters[m.OCPPVersion()].configuration(m, st)
}

func ReadProtocol(m *model.Model, st *State) core.ProtocolReadings {
	return adapters[m.OCPPVersion()].readProtocol(m, st)
}

// UpgradeTopology loads the only format used by v1 sites.
func UpgradeTopology(data []byte) ([]byte, error) { return ocpp16.UpgradeTopology(data) }

func UpgradeRecovery(m *model.Model, data []byte) ([]byte, error) {
	if m == nil {
		return nil, errors.New("saved charger has no model")
	}
	a, ok := adapters[m.OCPPVersion()]
	if !ok {
		return nil, fmt.Errorf("unsupported saved OCPP version %q", m.OCPPVersion())
	}
	if a.upgradeRecovery == nil {
		return nil, fmt.Errorf("saved OCPP version %q predates its supported storage format", m.OCPPVersion())
	}
	return a.upgradeRecovery(m, data)
}

func NativeStatus(arg string) string {
	for _, status := range NativeStatuses() {
		if strings.EqualFold(arg, status) {
			return status
		}
	}
	return ""
}

func NativeStatuses() []string {
	var statuses []string
	for _, version := range slices.Sorted(maps.Keys(adapters)) {
		for _, status := range adapters[version].statuses {
			if !slices.Contains(statuses, status) {
				statuses = append(statuses, status)
			}
		}
	}
	return statuses
}

func SupportsNativeStatus(version, status string) bool {
	return slices.Contains(adapters[version].statuses, status)
}

func StateForNativeStatus(status string) string {
	for _, version := range ProtocolVersions() {
		if state := adapters[version].stateForStatus(status); state != "" {
			return state
		}
	}
	return ""
}

func Protocol(name string) (core.Protocol, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = (&model.Model{}).OCPPVersion()
	}
	for _, a := range adapters {
		if strings.EqualFold(name, a.protocol.Version) || strings.EqualFold(name, a.protocol.Reported) {
			return a.protocol, true
		}
	}
	return core.Protocol{}, false
}

func ProtocolVersions() []string { return slices.Sorted(maps.Keys(adapters)) }

func ReportedVersions() []string {
	var versions []string
	for _, version := range ProtocolVersions() {
		versions = append(versions, adapters[version].protocol.Reported)
	}
	return versions
}

func NativeKey(m *model.Model, setting string) string {
	return adapters[m.OCPPVersion()].nativeKey(setting)
}

func CheckSetting(m *model.Model, name, value string) error {
	if m.OCPPVersion() == model.OCPP201 {
		return ocpp201.CheckSetting(name, value)
	}
	return nil
}

func CheckDeviceVariable(m *model.Model, v model.DeviceVariable) error {
	return ocpp201.CheckDeviceVariable(m, v)
}

func SettingName(m *model.Model, key string) string {
	return adapters[m.OCPPVersion()].settingName(key)
}

func ReadOnlyConfig(m *model.Model, key string) bool {
	return adapters[m.OCPPVersion()].readOnlyConfig(key)
}

func SplitConfiguration(m *model.Model, native map[string]string) (map[string]string, map[string]string) {
	return adapters[m.OCPPVersion()].splitConfiguration(native)
}

type adapter struct {
	protocol           core.Protocol
	new                func(Config) (core.Runtime, error)
	snapshot           func(*State, string, *model.Model, *Declared) Snapshot
	nativeReading      func(Snapshot, int) (ConnectorSnapshot, error)
	configuration      func(*model.Model, *State) []ConfigKey
	readProtocol       func(*model.Model, *State) core.ProtocolReadings
	upgradeRecovery    func(*model.Model, []byte) ([]byte, error)
	statuses           []string
	stateForStatus     func(string) string
	nativeKey          func(string) string
	settingName        func(string) string
	readOnlyConfig     func(string) bool
	splitConfiguration func(map[string]string) (map[string]string, map[string]string)
	normalizeFault     func(Fault) (Fault, error)
}

var adapters = map[string]adapter{
	model.OCPP201: {
		protocol:           ocpp201.Protocol,
		new:                ocpp201.New,
		snapshot:           ocpp201.SavedSnapshot,
		nativeReading:      ocpp201.NativeReading,
		configuration:      ocpp201.Configuration,
		readProtocol:       ocpp201.ReadProtocol,
		statuses:           ocpp201.Statuses,
		stateForStatus:     ocpp201.StateForStatus,
		nativeKey:          ocpp201.NativeKey,
		settingName:        ocpp201.SettingName,
		readOnlyConfig:     ocpp201.ReadOnlyConfig,
		splitConfiguration: ocpp201.SplitConfiguration,
		normalizeFault:     ocpp201.NormalizeFault,
	},
	model.OCPP16: {
		protocol:           ocpp16.Protocol,
		new:                ocpp16.New,
		snapshot:           ocpp16.SavedSnapshot,
		nativeReading:      ocpp16.NativeReading,
		configuration:      ocpp16.Configuration,
		readProtocol:       ocpp16.ReadProtocol,
		upgradeRecovery:    ocpp16.UpgradeRecovery,
		statuses:           ocpp16.Statuses,
		stateForStatus:     ocpp16.StateForStatus,
		nativeKey:          ocpp16.NativeKey,
		settingName:        ocpp16.SettingName,
		readOnlyConfig:     ocpp16.ReadOnlyConfig,
		splitConfiguration: ocpp16.SplitConfiguration,
		normalizeFault:     ocpp16.NormalizeFault,
	},
}
