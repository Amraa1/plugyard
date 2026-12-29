package preferences

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Amraa1/plugyard/internal/ev"
)

const (
	maxEntries = 200
	nameLength = 50
	// tagLength is the most that any OCPP version allows. The charger
	// applies the limit of its own version.
	tagLength = 36
)

// Tag is a test tag with a name of its own.
type Tag struct {
	Name string `json:"name"`
	Tag  string `json:"tag"`
}

// EV is a simulated EV, in the units that people use.
type EV struct {
	Name       string  `json:"name,omitempty"`
	BatteryKWh float64 `json:"batteryKwh"`
	// SoC and TargetSoC are percentages.
	SoC       float64 `json:"soc"`
	TargetSoC float64 `json:"targetSoc"`
	// MaxPowerKW is 0 for an EV without a limit of its own.
	MaxPowerKW float64 `json:"maxPowerKw"`
	// Curve names a built-in charge curve.
	Curve string `json:"curve"`
}

func (t Tag) name() string { return t.Name }
func (e EV) name() string  { return e.Name }

func (t Tag) check() error {
	if t.Tag == "" || t.Tag != strings.TrimSpace(t.Tag) || utf8.RuneCountInString(t.Tag) > tagLength {
		return errors.New("a tag has 1 to 36 characters")
	}
	return nil
}

func (e EV) check() error {
	_, err := e.Overrides()
	return err
}

// Overrides returns the parameters of a plug with this EV. It gives every
// parameter, so that nothing comes from a preset.
func (e EV) Overrides() (ev.Overrides, error) {
	curve, err := ev.BuiltinCurve(e.Curve)
	if err != nil {
		return ev.Overrides{}, err
	}
	p := ev.Params{
		BatteryWh: e.BatteryKWh * 1000, SoC: e.SoC / 100, TargetSoC: e.TargetSoC / 100, MaxPowerW: e.MaxPowerKW * 1000, Curve: curve,
	}
	if err := p.Validate(); err != nil {
		return ev.Overrides{}, err
	}
	if p.SoC > p.TargetSoC {
		return ev.Overrides{}, errors.New("the target state of charge must not be below the starting one")
	}
	return ev.Overrides{BatteryWh: &p.BatteryWh, SoC: &p.SoC, TargetSoC: &p.TargetSoC, MaxPowerW: &p.MaxPowerW, Curve: &p.Curve}, nil
}

// setList stores a list whose entries are all valid and have different names.
func setList[Entry interface {
	name() string
	check() error
}](target *[]Entry, raw json.RawMessage) string {
	entries := []Entry{}
	if isNull(raw) || json.Unmarshal(raw, &entries) != nil || len(entries) > maxEntries {
		return ReasonList
	}
	names := map[string]bool{}
	for _, entry := range entries {
		name := entry.name()
		if name == "" || name != strings.TrimSpace(name) || utf8.RuneCountInString(name) > nameLength || names[name] || entry.check() != nil {
			return ReasonList
		}
		names[name] = true
	}
	*target = entries
	return ""
}
