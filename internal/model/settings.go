package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
)

type settingKind int

const (
	durationSetting settingKind = iota
	boolSetting
	countSetting
	listSetting
)

var settings = map[string]settingKind{
	"heartbeatInterval":               durationSetting,
	"connectionTimeout":               durationSetting,
	"meterValueSampleInterval":        durationSetting,
	"meterValues":                     listSetting,
	"stopMeterValues":                 listSetting,
	"stopOnInvalidTag":                boolSetting,
	"transactionMessageAttempts":      countSetting,
	"transactionMessageRetryInterval": durationSetting,
	"allowOfflineUnknownTag":          boolSetting,
	"authorizationCache":              boolSetting,
	"authorizeOffline":                boolSetting,
	"authorizeRemoteStart":            boolSetting,
	"meterSaveInterval":               durationSetting,
	"startMeterValues":                listSetting,
	"txStartPoints":                   listSetting,
	"txStopPoints":                    listSetting,
	"alignedMeterInterval":            durationSetting,
	"alignedMeterValues":              listSetting,
}

// WithConfiguration validates one file's configuration and returns a model
// with it applied in place of any values inherited from the Chargerfile.
func WithConfiguration(m *Model, values, native map[string]any) (*Model, error) {
	copied := *m
	copied.Settings = cloneTextMap(m.Settings)
	copied.OCPPConfig = cloneTextMap(m.OCPPConfig)
	var problems []error
	for _, name := range slices.Sorted(maps.Keys(values)) {
		kind, ok := settings[name]
		if !ok {
			problems = append(problems, fmt.Errorf("settings.%s: use one of %s", name, strings.Join(slices.Sorted(maps.Keys(settings)), ", ")))
			continue
		}
		key := charger.NativeKey(m, name)
		if key == "" && name != "meterSaveInterval" {
			problems = append(problems, fmt.Errorf("settings.%s is not supported by OCPP %s", name, m.OCPPVersion()))
			continue
		}
		if _, duplicate := native[key]; key != "" && duplicate {
			problems = append(problems, fmt.Errorf("settings.%s and ocppConfig.%s set the same value", name, key))
			continue
		}
		value, err := parseSetting(kind, values[name], false)
		if err != nil {
			problems = append(problems, fmt.Errorf("settings.%s: %w", name, err))
			continue
		}
		if err := charger.CheckSetting(m, name, value); err != nil {
			problems = append(problems, fmt.Errorf("settings.%s: %w", name, err))
			continue
		}
		copied.Settings[name] = value
	}
	if m.OCPPVersion() != OCPP16 && len(native) > 0 {
		problems = append(problems, errors.New("declare OCPP 2.0.1 passthrough variables in the Chargerfile"))
		return &copied, errors.Join(problems...)
	}
	for _, key := range slices.Sorted(maps.Keys(native)) {
		switch name := charger.SettingName(m, key); {
		case charger.ReadOnlyConfig(m, key):
			problems = append(problems, fmt.Errorf("ocppConfig.%s is read-only", key))
		case name != "":
			value, err := parseSetting(settings[name], native[key], true)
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

// SettingsView formats setting values using plugyard's names and types.
func SettingsView(values map[string]string) map[string]any {
	out := make(map[string]any, len(values))
	for name, value := range values {
		switch settings[name] {
		case durationSetting, countSetting:
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				out[name] = value
			} else if settings[name] == countSetting {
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
