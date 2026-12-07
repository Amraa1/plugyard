package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

type settingKind int

const (
	durationSetting settingKind = iota
	boolSetting
	countSetting
	listSetting
)

type setting struct {
	key  string
	kind settingKind
}

var settings = map[string]setting{
	"heartbeatInterval":               {"HeartbeatInterval", durationSetting},
	"connectionTimeout":               {"ConnectionTimeOut", durationSetting},
	"meterValueSampleInterval":        {"MeterValueSampleInterval", durationSetting},
	"meterValues":                     {"MeterValuesSampledData", listSetting},
	"stopMeterValues":                 {"StopTxnSampledData", listSetting},
	"stopOnInvalidTag":                {"StopTransactionOnInvalidId", boolSetting},
	"transactionMessageAttempts":      {"TransactionMessageAttempts", countSetting},
	"transactionMessageRetryInterval": {"TransactionMessageRetryInterval", durationSetting},
	"allowOfflineUnknownTag":          {"AllowOfflineTxForUnknownId", boolSetting},
	"authorizationCache":              {"AuthorizationCacheEnabled", boolSetting},
	"authorizeOffline":                {"LocalAuthorizeOffline", boolSetting},
	"authorizeRemoteStart":            {"AuthorizeRemoteTxRequests", boolSetting},
	"meterSaveInterval":               {"MeterSaveInterval", durationSetting},
}

// ReadOnlyConfig reports whether OCPP 1.6 generates the key.
func ReadOnlyConfig(key string) bool {
	switch key {
	case "SupportedFeatureProfiles", "NumberOfConnectors", "GetConfigurationMaxKeys",
		"ChargeProfileMaxStackLevel", "ChargingScheduleAllowedChargingRateUnit",
		"ChargingScheduleMaxPeriods", "MaxChargingProfilesInstalled":
		return true
	}
	return false
}

func settingName(key string) string {
	for name, spec := range settings {
		if spec.key == key {
			return name
		}
	}
	return ""
}

// SplitConfiguration translates native keys to settings and keeps extra keys
// under their own names. Values stay in their wire form for lossless storage.
func SplitConfiguration(native map[string]string) (values, extra map[string]string) {
	for key, value := range native {
		if name := settingName(key); name != "" {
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
func MergeConfiguration(native, values, extra map[string]string) map[string]string {
	out := make(map[string]string, len(native)+len(values)+len(extra))
	maps.Copy(out, native)
	maps.Copy(out, extra)
	for name, value := range values {
		if spec, ok := settings[name]; ok {
			out[spec.key] = value
		}
	}
	return out
}

// WithConfiguration validates one file's configuration and returns a model
// with it applied in place of any values inherited from the Chargerfile.
func (m *Model) WithConfiguration(values, native map[string]any) (*Model, error) {
	copied := *m
	copied.Settings = cloneTextMap(m.Settings)
	copied.OCPPConfig = cloneTextMap(m.OCPPConfig)
	var problems []error
	for _, name := range slices.Sorted(maps.Keys(values)) {
		spec, ok := settings[name]
		if !ok {
			problems = append(problems, fmt.Errorf("settings.%s: use one of %s", name, strings.Join(slices.Sorted(maps.Keys(settings)), ", ")))
			continue
		}
		if _, duplicate := native[spec.key]; duplicate {
			problems = append(problems, fmt.Errorf("settings.%s and ocppConfig.%s set the same value", name, spec.key))
			continue
		}
		value, err := parseSetting(spec.kind, values[name], false)
		if err != nil {
			problems = append(problems, fmt.Errorf("settings.%s: %w", name, err))
			continue
		}
		copied.Settings[name] = value
	}
	for _, key := range slices.Sorted(maps.Keys(native)) {
		switch name := settingName(key); {
		case ReadOnlyConfig(key):
			problems = append(problems, fmt.Errorf("ocppConfig.%s is read-only", key))
		case name != "":
			value, err := parseSetting(settings[name].kind, native[key], true)
			if err != nil {
				problems = append(problems, fmt.Errorf("ocppConfig.%s: %w", key, err))
				continue
			}
			copied.Settings[name] = value
		default:
			switch value := native[key].(type) {
			case string, int, int64, uint64, float64, bool:
				copied.OCPPConfig[key] = fmt.Sprint(value)
			default:
				problems = append(problems, fmt.Errorf("ocppConfig.%s: give a single text value", key))
			}
		}
	}
	return &copied, errors.Join(problems...)
}

func cloneTextMap(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	maps.Copy(out, values)
	return out
}

func parseSetting(kind settingKind, value any, native bool) (string, error) {
	text := fmt.Sprint(value)
	switch kind {
	case durationSetting:
		if !native {
			d, err := time.ParseDuration(text)
			if err != nil || d < 0 || d%time.Second != 0 {
				return "", errors.New("use a non-negative duration in whole seconds, such as 30s or 2m")
			}
			return strconv.FormatInt(int64(d/time.Second), 10), nil
		}
		fallthrough
	case countSetting:
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || n < 0 {
			return "", errors.New("use a non-negative whole number")
		}
		if kind == durationSetting && n > int64((1<<63-1)/time.Second) {
			return "", errors.New("duration is too long")
		}
		return strconv.FormatInt(n, 10), nil
	case boolSetting:
		switch strings.ToLower(text) {
		case "true", "false":
			return strings.ToLower(text), nil
		}
		return "", errors.New("use true or false")
	case listSetting:
		switch items := value.(type) {
		case string:
			return items, nil
		case []any:
			if !native {
				names := make([]string, 0, len(items))
				for _, item := range items {
					name, ok := item.(string)
					if !ok || strings.Contains(name, ",") {
						return "", errors.New("use a list of meter value names")
					}
					names = append(names, name)
				}
				return strings.Join(names, ","), nil
			}
		}
		return "", errors.New("use a list of meter value names or comma-separated text")
	}
	return "", errors.New("unknown setting type")
}

// SettingsView formats native values using plugyard's names and types.
func SettingsView(native map[string]string) map[string]any {
	values, _ := SplitConfiguration(native)
	out := make(map[string]any, len(values))
	for name, value := range values {
		switch settings[name].kind {
		case durationSetting, countSetting:
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				out[name] = value
			} else if settings[name].kind == countSetting {
				out[name] = n
			} else {
				out[name] = (time.Duration(n) * time.Second).String()
			}
		case boolSetting:
			out[name] = strings.EqualFold(value, "true")
		case listSetting:
			items := []string{}
			for item := range strings.SplitSeq(value, ",") {
				if item = strings.TrimSpace(item); item != "" {
					items = append(items, item)
				}
			}
			out[name] = items
		}
	}
	return out
}
