package ocpp16

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

var Protocol = core.Protocol{
	Version: model.OCPP16, Reported: "1.6J",
	VendorLength: 20, ModelLength: 20, FirmwareLength: 50, TagLength: 20,
}

// keyKind is what a configuration key holds.
type keyKind int

const (
	kindText keyKind = iota
	kindInt
	kindBool
	kindMeasurands
)

type keySpec struct {
	kind     keyKind
	readonly bool
}

// knownKeys are the configuration keys the charger acts on. Keys a
// Chargerfile adds besides these are text the CSMS can read and change.
var knownKeys = map[string]keySpec{
	"AllowOfflineTxForUnknownId":              {kind: kindBool},
	"AuthorizationCacheEnabled":               {kind: kindBool},
	"AuthorizeRemoteTxRequests":               {kind: kindBool},
	"ChargeProfileMaxStackLevel":              {kind: kindInt, readonly: true},
	"ChargingScheduleAllowedChargingRateUnit": {kind: kindText, readonly: true},
	"ChargingScheduleMaxPeriods":              {kind: kindInt, readonly: true},
	"MaxChargingProfilesInstalled":            {kind: kindInt, readonly: true},
	"ConnectionTimeOut":                       {kind: kindInt},
	"GetConfigurationMaxKeys":                 {kind: kindInt, readonly: true},
	"HeartbeatInterval":                       {kind: kindInt},
	"LocalAuthorizeOffline":                   {kind: kindBool},
	"MeterSaveInterval":                       {kind: kindInt},
	"MeterValueSampleInterval":                {kind: kindInt},
	"MeterValuesSampledData":                  {kind: kindMeasurands},
	"NumberOfConnectors":                      {kind: kindInt, readonly: true},
	"StopTransactionOnInvalidId":              {kind: kindBool},
	"StopTxnSampledData":                      {kind: kindMeasurands},
	"SupportedFeatureProfiles":                {kind: kindText, readonly: true},
	"TransactionMessageAttempts":              {kind: kindInt},
	"TransactionMessageRetryInterval":         {kind: kindInt},
}

// maxConfigKeys is how many keys one GetConfiguration answer may carry.
const maxConfigKeys = 500

// configBool reads a configuration key holding true or false. The caller
// holds c.mu.
func (c *Charger) configBool(key string) bool {
	return strings.EqualFold(strings.TrimSpace(c.config[key]), "true")
}

// configInt reads a configuration key holding a number, or returns fallback.
// The caller holds c.mu.
func (c *Charger) configInt(key string, fallback int) int {
	n, err := strconv.Atoi(strings.TrimSpace(c.config[key]))
	if err != nil {
		return fallback
	}
	return n
}

// getConfiguration answers GetConfiguration.
func (c *Charger) getConfiguration(req v16.GetConfigurationRequest) v16.GetConfigurationResponse {
	c.mu.Lock()
	defer c.mu.Unlock()

	var resp v16.GetConfigurationResponse
	keys := req.Key
	if len(keys) == 0 {
		for key := range c.config {
			keys = append(keys, key)
		}
		sort.Strings(keys)
	}
	for _, key := range keys {
		value, ok := c.config[key]
		if !ok {
			resp.UnknownKey = append(resp.UnknownKey, key)
			continue
		}
		if len(resp.ConfigurationKey) == maxConfigKeys {
			break
		}
		resp.ConfigurationKey = append(resp.ConfigurationKey, v16.KeyValue{
			Key:      key,
			Readonly: knownKeys[key].readonly,
			Value:    value,
		})
	}
	return resp
}

// changeConfiguration answers ChangeConfiguration, and applies the change at
// once when it accepts it.
func (c *Charger) changeConfiguration(req v16.ChangeConfigurationRequest) string {
	c.mu.Lock()
	defer c.unlock()

	if _, exists := c.config[req.Key]; !exists {
		return v16.StatusNotSupported
	}
	spec := knownKeys[req.Key]
	value := strings.TrimSpace(req.Value)
	if spec.readonly || len(value) > 500 || !validValue(spec.kind, value) {
		c.event("the CSMS tried to set %s to %q, which was rejected", req.Key, req.Value)
		return v16.StatusRejected
	}

	c.config[req.Key] = value
	c.overrides[req.Key] = value
	c.dirty = true
	c.event("the CSMS set %s to %q", req.Key, value)

	switch req.Key {
	case "HeartbeatInterval":
		select {
		case c.heartbeatChanged <- struct{}{}:
		default:
		}
	case "MeterValueSampleInterval":
		// Running transactions follow the new interval from now on.
		interval := c.configSeconds(req.Key)
		for _, k := range c.connectors {
			if k.tx == nil {
				continue
			}
			k.tx.nextSample = time.Time{}
			if interval > 0 {
				k.tx.nextSample = time.Now().Add(interval)
			}
		}
	case "AuthorizationCacheEnabled":
		if !c.configBool(req.Key) {
			c.authCache = map[string]v16.IDTagInfo{}
		}
	}
	return v16.StatusAccepted
}

func validValue(kind keyKind, value string) bool {
	switch kind {
	case kindInt:
		n, err := strconv.Atoi(value)
		return err == nil && n >= 0
	case kindBool:
		return strings.EqualFold(value, "true") || strings.EqualFold(value, "false")
	case kindMeasurands:
		if value == "" {
			return true
		}
		for _, name := range strings.Split(value, ",") {
			if !slices.Contains(v16.Measurands, strings.TrimSpace(name)) {
				return false
			}
		}
	}
	return true
}

// baseConfig returns the configuration keys of a model before the CSMS has
// changed any: the charger's own defaults, then what the Chargerfile sets.
func baseConfig(m *model.Model) map[string]string {
	config := map[string]string{}
	for key, value := range defaultConfig {
		config[key] = value
	}
	for key, value := range mergeConfiguration(m.Config, m.Settings, m.OCPPConfig) {
		if !ReadOnlyConfig(key) {
			config[key] = value
		}
	}
	config["NumberOfConnectors"] = strconv.Itoa(len(m.Connectors))
	return config
}

// Configuration lists the configuration keys of a charger of the given
// model with the given state, sorted by key. A nil state is a charger that
// has never run.
func Configuration(m *model.Model, st *State) []ConfigKey {
	config := baseConfig(m)
	if st != nil {
		recovery, _ := recoverAdapter(st)
		for key, value := range mergeConfiguration(nil, st.Settings, recovery.Config) {
			config[key] = value
		}
	}
	keys := make([]ConfigKey, 0, len(config))
	for key, value := range config {
		keys = append(keys, ConfigKey{Key: key, Value: value, Readonly: knownKeys[key].readonly})
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })
	return keys
}

var settingKeys = map[string]string{
	"heartbeatInterval":               "HeartbeatInterval",
	"connectionTimeout":               "ConnectionTimeOut",
	"meterValueSampleInterval":        "MeterValueSampleInterval",
	"meterValues":                     "MeterValuesSampledData",
	"stopMeterValues":                 "StopTxnSampledData",
	"stopOnInvalidTag":                "StopTransactionOnInvalidId",
	"transactionMessageAttempts":      "TransactionMessageAttempts",
	"transactionMessageRetryInterval": "TransactionMessageRetryInterval",
	"allowOfflineUnknownTag":          "AllowOfflineTxForUnknownId",
	"authorizationCache":              "AuthorizationCacheEnabled",
	"authorizeOffline":                "LocalAuthorizeOffline",
	"authorizeRemoteStart":            "AuthorizeRemoteTxRequests",
	"meterSaveInterval":               "MeterSaveInterval",
}

func NativeKey(setting string) string { return settingKeys[setting] }

func SettingName(key string) string {
	for name, native := range settingKeys {
		if key == native {
			return name
		}
	}
	return ""
}

func ReadOnlyConfig(key string) bool { return knownKeys[key].readonly }

// SplitConfiguration translates native keys to settings and keeps extra keys
// under their own names. Values stay in their wire form for lossless storage.
func SplitConfiguration(native map[string]string) (values, extra map[string]string) {
	for key, value := range native {
		if name := SettingName(key); name != "" {
			if values == nil {
				values = map[string]string{}
			}
			values[name] = value
		} else {
			if extra == nil {
				extra = map[string]string{}
			}
			extra[key] = value
		}
	}
	return values, extra
}

// MergeConfiguration overlays settings and extra keys on native values.
func mergeConfiguration(native, values, extra map[string]string) map[string]string {
	out := make(map[string]string, len(native)+len(values)+len(extra))
	maps.Copy(out, native)
	maps.Copy(out, extra)
	for name, value := range values {
		if key := NativeKey(name); key != "" {
			out[key] = value
		}
	}
	return out
}
