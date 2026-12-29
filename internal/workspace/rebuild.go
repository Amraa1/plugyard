package workspace

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/logfile"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/names"
	"github.com/Amraa1/plugyard/internal/store"
)

// PasswordVariable is the environment variable that a rebuilt site file names
// where a password belongs. Passwords are never saved, so it cannot have them.
const PasswordVariable = "PLUGYARD_CSMS_PASSWORD"

// The variables that a rebuilt site file names for a CSMS address with a
// secret in it, and for a secret OCPP configuration key.
const (
	addressVariable = "PLUGYARD_CSMS_URL"
	keyVariable     = "PLUGYARD_OCPP_"
)

// references are the environment variables that stand for the secrets of a
// site, with their values. The saved settings do not tell which ones came
// from a variable, so none is written to a file.
type references map[string]string

// to returns a reference to a variable with the given value. Another value
// under the same name gets a number.
func (r references) to(name, value string) string {
	for n := 1; ; n++ {
		numbered := name
		if n > 1 {
			numbered += "_" + strconv.Itoa(n)
		}
		if have, taken := r[numbered]; !taken || have == value {
			r[numbered] = value
			return "${" + numbered + "}"
		}
	}
}

// has reports whether text is a reference that to returned.
func (r references) has(text string) bool {
	name, ok := strings.CutPrefix(text, "${")
	if !ok {
		return false
	}
	_, known := r[strings.TrimSuffix(name, "}")]
	return known && strings.HasSuffix(name, "}")
}

var notInVariable = regexp.MustCompile(`[^A-Z0-9]+`)

// keys takes the secret configuration keys out of a model, since a Chargerfile
// has no references. The site file sets them for the charger instead.
func (r references) keys(m *model.Model) (*model.Model, map[string]string) {
	var secret map[string]string
	for _, key := range slices.Sorted(maps.Keys(m.OCPPConfig)) {
		if value := m.OCPPConfig[key]; value != "" && SecretName.MatchString(key) {
			if secret == nil {
				without := *m
				without.OCPPConfig = maps.Clone(m.OCPPConfig)
				m, secret = &without, map[string]string{}
			}
			delete(m.OCPPConfig, key)
			secret[key] = r.to(keyVariable+notInVariable.ReplaceAllString(strings.ToUpper(key), "_"), value)
		}
	}
	return m, secret
}

// Rebuild writes the files of a saved site from its saved settings, as
// CreateSite does for a new one. The caller checks that they say the same.
// secrets has the values of the environment variables that the site file
// refers to, except for the password, which is not saved.
func (w Workspace) Rebuild(saved store.Site) (path string, secrets map[string]string, undo func(), err error) {
	files := &written{}
	defer func() {
		if err != nil {
			files.undo()
		}
	}()
	site := siteYAML{
		Name:        saved.Meta.Name,
		ConnectRate: saved.Meta.ConnectRate,
		Chargers:    yaml.Node{Kind: yaml.MappingNode},
		refs:        references{},
	}
	if saved.Meta.Speed != 1 {
		site.Speed = saved.Meta.Speed
	}
	for name, preset := range saved.Meta.EVs {
		if site.EVs == nil {
			site.EVs = map[string]evYAML{}
		}
		site.EVs[name] = writeEV(preset)
	}
	if saved.Meta.LogMaxSize != 0 || saved.Meta.LogFiles != 0 {
		site.Log = &logYAML{Files: saved.Meta.LogFiles}
		if size := saved.Meta.LogMaxSize; size != 0 {
			site.Log.MaxSize = shortest(float64(size), []unit{{"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"B", 1}}, func(s string) (float64, error) {
				n, err := logfile.ParseSize(s)
				return float64(n), err
			})
		}
	}
	if saved.Meta.AllowUploads != nil || saved.Meta.UploadsInsecureSkipVerify {
		site.Uploads = &uploadsYAML{saved.Meta.AllowUploads, saved.Meta.UploadsInsecureSkipVerify}
	}

	shared := true
	for _, c := range saved.Chargers {
		shared = shared && csmsOf(c.Spec) == csmsOf(saved.Chargers[0].Spec)
	}
	if shared && len(saved.Chargers) > 0 {
		csms := site.refs.csms(saved.Chargers[0].Spec)
		site.CSMS = &csms
	}
	models, err := w.knownModels()
	if err != nil {
		return "", nil, nil, err
	}
	var entries []*entryYAML
	alike := map[string]*entryYAML{}
	for _, c := range saved.Chargers {
		var ocppConfig map[string]string
		key, err := json.Marshal(c.Spec.Model)
		if err != nil {
			return "", nil, nil, err
		}
		known, ok := models[string(key)]
		if !ok {
			var m *model.Model
			m, ocppConfig = site.refs.keys(c.Spec.Model)
			if key, err = json.Marshal(m); err != nil {
				return "", nil, nil, err
			}
			if known, ok = models[string(key)]; !ok {
				text, err := RebuildModel(m)
				if err != nil {
					return "", nil, nil, fmt.Errorf("charger %q: %w", c.ID, err)
				}
				known = knownModel{name: folderName(m.Name) + ".yaml", text: text}
			}
		}
		if known.path == "" {
			if known.path, err = w.addModel(files, known.name, known.text); err != nil {
				return "", nil, nil, err
			}
			models[string(key)] = known
		}
		entry := entryYAML{Model: "../../models/" + filepath.Base(known.path), EV: c.Spec.EV, OCPPConfig: ocppConfig, State: writeState(c.Spec.Declared, c.Spec.Model)}
		if !shared {
			csms := site.refs.csms(c.Spec)
			entry.CSMS = &csms
		}
		// A name that the user gave stays in the file, which can give one
		// only to an entry of one charger.
		if !names.Generated(c.Name) {
			entry.Name = c.Name
		}
		same, err := yaml.Marshal(entry)
		if err != nil {
			return "", nil, nil, err
		}
		if alike[string(same)] == nil {
			alike[string(same)] = &entry
			entries = append(entries, &entry)
		}
		alike[string(same)].IDs = append(alike[string(same)].IDs, c.ID)
	}
	for _, entry := range entries {
		if err := site.add(*entry); err != nil {
			return "", nil, nil, err
		}
	}
	text, err := site.encode()
	if err != nil {
		return "", nil, nil, err
	}
	if path, err = w.addSite(files, saved.Meta.Name, text, 0o644, false); err != nil {
		return "", nil, nil, err
	}
	return path, site.refs, files.undo, nil
}

// csms is csmsOf, with a reference for an address that holds a secret.
func (r references) csms(spec store.Spec) csmsYAML {
	csms := csmsOf(spec)
	if secretURL.MatchString(csms.URL) {
		csms.URL = r.to(addressVariable, csms.URL)
	}
	return csms
}

func csmsOf(spec store.Spec) csmsYAML {
	csms := csmsYAML{URL: spec.CSMSURL, InsecureSkipVerify: spec.InsecureSkipVerify}
	if spec.HasPassword {
		csms.Password = "${" + PasswordVariable + "}"
	}
	return csms
}

// knownModel is a Chargerfile that has a model already, or the text for one.
type knownModel struct {
	path string
	name string
	text []byte
}

// knownModels finds the library and ready-made models by what they declare.
func (w Workspace) knownModels() (map[string]knownModel, error) {
	known := map[string]knownModel{}
	for _, g := range model.Generics() {
		key, err := json.Marshal(g.Model)
		if err != nil {
			return nil, err
		}
		known[string(key)] = knownModel{name: g.ID + ".yaml", text: ReadyMade(g)}
	}
	library, err := w.Models()
	if err != nil {
		return nil, err
	}
	for _, m := range library {
		if m.Model == nil {
			continue
		}
		key, err := json.Marshal(m.Model)
		if err != nil {
			return nil, err
		}
		if known[string(key)].path == "" {
			known[string(key)] = knownModel{path: m.Path}
		}
	}
	return known, nil
}

type modelYAML struct {
	NewModel     `yaml:",inline"`
	Settings     map[string]any `yaml:"settings,omitempty"`
	OCPPConfig   any            `yaml:"ocppConfig,omitempty"`
	OnEvFull     string         `yaml:"onEvFull,omitempty"`
	StartOn      string         `yaml:"startOn,omitempty"`
	StartTag     string         `yaml:"startTag,omitempty"`
	DataTransfer []string       `yaml:"dataTransfer,omitempty"`
}

type variableYAML struct {
	Component         string `yaml:"component"`
	ComponentInstance string `yaml:"componentInstance,omitempty"`
	Variable          string `yaml:"variable"`
	VariableInstance  string `yaml:"variableInstance,omitempty"`
	EVSE              int    `yaml:"evse,omitempty"`
	Connector         int    `yaml:"connector,omitempty"`
	Value             string `yaml:"value"`
}

// RebuildModel writes a Chargerfile that declares exactly the given model.
func RebuildModel(m *model.Model) ([]byte, error) {
	voltage, phases := m.Supply()
	file := modelYAML{
		NewModel: NewModel{Vendor: m.Vendor, Model: m.Name, Firmware: m.Firmware, OCPP: m.OCPPVersion(), Phases: phases, Voltage: voltage},
		Settings: model.SettingsView(m.Settings),
		OnEvFull: m.OnEvFull, StartOn: m.StartOn, StartTag: m.StartTag, DataTransfer: m.DataTransfer,
	}
	for name, value := range file.Settings {
		// Keep the spacing of a list that was written as text.
		if items, ok := value.([]string); ok && strings.Join(items, ",") != m.Settings[name] {
			file.Settings[name] = m.Settings[name]
		}
	}
	if len(m.OCPPConfig) > 0 {
		file.OCPPConfig = m.OCPPConfig
	}
	var variables []variableYAML
	for _, v := range m.Variables {
		variables = append(variables, variableYAML{v.Component, v.ComponentInstance, v.Variable, v.VariableInstance, v.EVSE, v.Connector, v.Value})
	}
	if variables != nil {
		file.OCPPConfig = variables
	}
	for _, e := range m.EVSEs {
		evse := NewEVSE{ID: e.ID, MaxPower: writePower(float64(e.MaxPower))}
		for _, c := range e.Connectors {
			evse.Connectors = append(evse.Connectors, NewConnector{Type: c.Type})
		}
		file.EVSEs = append(file.EVSEs, evse)
	}
	var out bytes.Buffer
	out.WriteString(schemaLine("chargerfile"))
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(file); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	again, err := model.Parse(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("the saved model %q cannot be written as a Chargerfile: %w", m.Name, err)
	}
	want, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if got, err := json.Marshal(again); err != nil || !bytes.Equal(got, want) {
		return nil, fmt.Errorf("the saved model %q has settings that a Chargerfile cannot give", m.Name)
	}
	return out.Bytes(), nil
}

type unit struct {
	suffix string
	factor float64
}

// shortest writes a value in the largest unit that reads back as exactly the
// same value, with as few decimals as that takes.
func shortest(value float64, units []unit, parse func(string) (float64, error)) string {
	for _, u := range units {
		if math.Abs(value) < u.factor && u.factor > 1 {
			continue
		}
		for decimals := range 17 {
			text := strconv.FormatFloat(value/u.factor, 'f', decimals, 64) + u.suffix
			if got, err := parse(text); err == nil && got == value {
				return text
			}
		}
	}
	last := units[len(units)-1]
	return strconv.FormatFloat(value/last.factor, 'f', -1, 64) + last.suffix
}

func writePower(watts float64) string {
	return shortest(watts, []unit{{"kW", 1e3}, {"W", 1}}, func(s string) (float64, error) {
		p, err := model.ParsePower(s)
		return float64(p), err
	})
}

func writePercent(fraction float64) string {
	return shortest(fraction, []unit{{"%", 0.01}}, ev.ParsePercent)
}

type evYAML struct {
	Battery   string `yaml:"battery,omitempty"`
	SoC       string `yaml:"soc,omitempty"`
	MaxPower  string `yaml:"maxPower,omitempty"`
	TargetSoC string `yaml:"targetSoc,omitempty"`
	Curve     any    `yaml:"curve,omitempty"`
}

func writeEV(o ev.Overrides) evYAML {
	var out evYAML
	if o.BatteryWh != nil {
		out.Battery = shortest(*o.BatteryWh, []unit{{"kWh", 1e3}, {"Wh", 1}}, ev.ParseEnergy)
	}
	if o.SoC != nil {
		out.SoC = writePercent(*o.SoC)
	}
	if o.MaxPowerW != nil {
		out.MaxPower = writePower(*o.MaxPowerW)
	}
	if o.TargetSoC != nil {
		out.TargetSoC = writePercent(*o.TargetSoC)
	}
	if o.Curve != nil {
		if out.Curve = o.Curve.Name; o.Curve.Name == "" {
			points := [][]string{}
			for _, p := range o.Curve.Points {
				points = append(points, []string{writePercent(p.SoC), writePercent(p.Fraction)})
			}
			out.Curve = points
		}
	}
	return out
}

type stateYAML struct {
	Connection string                 `yaml:"connection,omitempty"`
	Fault      *yaml.Node             `yaml:"fault,omitempty"`
	Connectors map[int]*connectorYAML `yaml:"connectors,omitempty"`
	EVSEs      map[int]*connectorYAML `yaml:"evses,omitempty"`
}

type connectorYAML struct {
	EV    string     `yaml:"ev,omitempty"`
	Renew string     `yaml:"renew,omitempty"`
	Fault *faultYAML `yaml:"fault,omitempty"`
}

type faultYAML struct {
	Kind          string `yaml:"kind,omitempty"`
	Code          string `yaml:"code,omitempty"`
	Info          string `yaml:"info,omitempty"`
	VendorCode    string `yaml:"vendorCode,omitempty"`
	StopsCharging *bool  `yaml:"stopsCharging,omitempty"`
}

func writeFault(f *charger.Fault) *faultYAML {
	if f == nil {
		return nil
	}
	return &faultYAML{f.Kind, f.Code, f.Info, f.VendorCode, f.StopsCharging}
}

func writeState(d *charger.Declared, m *model.Model) *stateYAML {
	if d.Empty() {
		return nil
	}
	out := &stateYAML{Connection: d.Connection}
	if d.FaultDeclared {
		// No fault, declared as such, is written as null.
		out.Fault = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
		if d.Fault != nil {
			_ = out.Fault.Encode(writeFault(d.Fault))
		}
	}
	for _, k := range d.Connectors {
		c := &connectorYAML{Fault: writeFault(k.Fault)}
		if k.EV != nil {
			c.EV = k.EV.Preset
			if k.EV.Renew > 0 {
				c.Renew = k.EV.Renew.String()
			}
		}
		if k.WholeEVSE {
			if out.EVSEs == nil {
				out.EVSEs = map[int]*connectorYAML{}
			}
			out.EVSEs[k.EVSE] = c
			continue
		}
		if out.Connectors == nil {
			out.Connectors = map[int]*connectorYAML{}
		}
		out.Connectors[k.NativeID(m)] = c
	}
	return out
}
