package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/model"
)

// Inspection is everything "plugyard inspect" shows about a charger.
type Inspection struct {
	Site          string `json:"site"`
	Name          string `json:"name"`
	ChargePointID string `json:"chargePointId"`
	// Powered is not printed, because Connection already tells.
	Powered bool `json:"-"`
	// Connection is "stopped" for a charger that is powered off.
	Connection  string        `json:"state"`
	OCPP        InspectedOCPP `json:"ocpp"`
	Unavailable bool          `json:"unavailable,omitempty"`
	CSMSURL     string        `json:"csmsUrl"`

	Model InspectedModel `json:"model"`
	// Declared is the state the site file says the charger is in each time
	// it powers on, when it declares any.
	Declared   *InspectedDeclared   `json:"declared,omitempty"`
	Connectors []InspectedConnector `json:"connectors"`
	// Fault is a fault of the charger as a whole.
	Fault            *charger.Fault     `json:"fault,omitempty"`
	ChargingProfiles []InspectedProfile `json:"chargingProfiles"`
	Settings         map[string]any     `json:"settings"`
	// QueuedMessages lists the actions of the messages still owed to the
	// CSMS, in order.
	QueuedMessages []string `json:"queuedMessages"`
	// AuthorizationCache lists the tags the charger remembers, when the
	// cache is on.
	AuthorizationCache map[string]charger.AuthorizationReading `json:"authorizationCache,omitempty"`
	MessagesSent       int64                                   `json:"messagesSent"`
	MessagesReceived   int64                                   `json:"messagesReceived"`
}

type InspectedOCPP struct {
	charger.ChargerOCPP
	Configuration []charger.ConfigKey `json:"configuration"`
}

// InspectedDeclared is a charger's declared state.
type InspectedDeclared struct {
	// Connection is "offline" or "stopped" when the file declares one.
	Connection    string                       `json:"connection,omitempty"`
	Connectors    []InspectedDeclaredConnector `json:"connectors,omitempty"`
	Fault         *charger.Fault               `json:"fault,omitempty"`
	FaultDeclared bool                         `json:"faultDeclared,omitempty"`
}

type InspectedDeclaredConnector struct {
	// ID is 0 for the charger as a whole.
	ID int `json:"-"`
	model.Place
	OCPP *charger.ConnectorOCPP `json:"ocpp,omitempty"`
	// EV names the EV preset of the EV plugged in.
	EV string `json:"ev,omitempty"`
	// Renew is the time after which that EV is renewed once it is full,
	// such as "5m0s", when it is renewed.
	Renew string         `json:"renew,omitempty"`
	Fault *charger.Fault `json:"fault,omitempty"`
}

type InspectedModel struct {
	Vendor   string `json:"vendor"`
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
	// OCPP is the OCPP version the charger speaks, such as "1.6".
	OCPP     string  `json:"ocpp"`
	Voltage  float64 `json:"voltage"`
	Phases   int     `json:"phases"`
	OnEvFull string  `json:"onEvFull"`
	StartOn  string  `json:"startOn"`
}

type InspectedConnector struct {
	model.Place
	OCPP               charger.ConnectorOCPP `json:"ocpp"`
	State              string                `json:"state"`
	CablePlugged       bool                  `json:"cablePlugged"`
	CableLocked        bool                  `json:"cableLocked,omitempty"`
	TagAccepted        bool                  `json:"tagAccepted"`
	TransactionRunning bool                  `json:"transactionRunning"`
	Type               string                `json:"type"`
	MaxPowerW          float64               `json:"maxPowerW"`
	PowerW             float64               `json:"powerW"`
	MeterWh            float64               `json:"meterWh"`
	// Unavailable says the CSMS made the connector unavailable.
	Unavailable bool                  `json:"unavailable,omitempty"`
	Fault       *charger.Fault        `json:"fault,omitempty"`
	EV          *InspectedEV          `json:"ev,omitempty"`
	Transaction *InspectedTransaction `json:"transaction,omitempty"`
}

type InspectedEV struct {
	// SoC and TargetSoC run from 0 to 1.
	SoC       float64 `json:"soc"`
	TargetSoC float64 `json:"targetSoc"`
	BatteryWh float64 `json:"batteryWh"`
	// MaxPowerW is zero for an EV with no limit of its own.
	MaxPowerW float64 `json:"maxPowerW"`
}

type InspectedProfile struct {
	ID       int    `json:"-"`
	Purpose  string `json:"-"`
	Kind     string `json:"-"`
	Priority int    `json:"-"`
	Periods  string `json:"-"`
	model.Place
	OCPP    *charger.ConnectorOCPP `json:"ocpp,omitempty"`
	Profile json.RawMessage        `json:"profile"`
}

type InspectedTransaction struct {
	ID          json.RawMessage `json:"id"`
	DisplayID   string          `json:"-"`
	IDTag       string          `json:"idTag"`
	TagType     string          `json:"type"`
	ParentIDTag string          `json:"parentIdTag,omitempty"`
	StartedAt   string          `json:"startedAt,omitempty"`
}

// Inspect finds the charger an argument names and returns everything
// known about it.
func Inspect(ctx context.Context, siteName, arg string) (Inspection, error) {
	var none Inspection
	if IsPattern(arg) {
		return none, &Error{Kind: InvalidRequest, Err: fmt.Errorf("this shows one charger, so %q cannot be a pattern", arg)}
	}
	w, err := Open(ctx, siteName)
	if err != nil {
		return none, err
	}
	defer w.Close()
	targets, err := w.Match(arg, nil)
	if err != nil {
		return none, err
	}
	if len(targets) == 0 {
		return none, NoMatch(arg)
	}
	t := targets[0]

	var details control.Inspection
	if t.client != nil {
		if details, err = t.client.Inspect(ctx, t.State.ChargePointID); err != nil {
			return none, &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not answer: %w", t.State.Site, err)}
		}
	} else {
		for _, s := range w.saved {
			for _, c := range s.Chargers {
				if s.Meta.Name == t.State.Site && c.ID == t.State.ChargePointID {
					details = control.Inspection{Model: c.Spec.Model, CSMSURL: c.Spec.CSMSURL, State: c.State, Declared: c.Spec.Declared}
				}
			}
		}
	}
	if details.Model == nil {
		return none, fmt.Errorf("charger %s has no saved state to inspect", t.State.ChargePointID)
	}
	return inspect(t.State, details), nil
}

// inspect puts together what is known about a charger: what it shows right
// now, and the state behind that.
func inspect(now control.ChargerState, details control.Inspection) Inspection {
	// A charger that is powered off is shown as it will start: in its
	// declared state, where it has one.
	if !now.Powered {
		details.State = details.Declared.Over(details.State, details.Model)
	}
	m := details.Model
	voltage, phases := m.Supply()
	view := Inspection{
		Site:          now.Site,
		Name:          now.Name,
		ChargePointID: now.ChargePointID,
		Powered:       now.Powered,
		Connection:    now.Connection,
		OCPP:          InspectedOCPP{ChargerOCPP: now.OCPP, Configuration: charger.Configuration(m, details.State)}, Unavailable: now.Unavailable,
		CSMSURL: details.CSMSURL,
		Model: InspectedModel{
			Vendor: m.Vendor, Model: m.Name, Firmware: m.Firmware, OCPP: m.OCPPVersion(),
			Voltage: voltage, Phases: phases, OnEvFull: m.OnEvFull, StartOn: m.StartOn,
		},
		ChargingProfiles: []InspectedProfile{},
		QueuedMessages:   []string{},
		MessagesSent:     now.MessagesSent,
		MessagesReceived: now.MessagesReceived,
	}

	config := map[string]string{}
	for _, key := range view.OCPP.Configuration {
		config[key.Key] = key.Value
	}
	settings, _ := charger.SplitConfiguration(m, config)
	view.Settings = model.SettingsView(settings)
	view.Declared = DeclaredView(details.Declared, m)

	saved := map[int]charger.ConnectorState{}
	native := charger.ReadProtocol(m, details.State)
	if st := details.State; st != nil {
		view.Fault = st.Fault
		// A firmware update replaces the firmware the model came with.
		if version := charger.InstalledFirmware(st); version != "" {
			view.Model.Firmware = version
		}
		for _, profile := range native.Profiles {
			p := InspectedProfile{
				Place: profile.Place, Profile: profile.Profile,
				ID: profile.ID, Purpose: profile.Purpose, Kind: profile.Kind, Priority: profile.Priority, Periods: profile.Periods,
			}
			if profile.ConnectorID > 0 {
				p.OCPP = &charger.ConnectorOCPP{ConnectorID: profile.ConnectorID}
			}
			view.ChargingProfiles = append(view.ChargingProfiles, p)
		}
		view.AuthorizationCache = native.Authorization
		for _, q := range native.Queued {
			view.QueuedMessages = append(view.QueuedMessages, q.Action)
		}
		for _, k := range st.Connectors {
			saved[k.NativeID(m)] = k
		}
	}
	shown := map[model.Place]charger.ConnectorSnapshot{}
	for _, k := range now.Connectors {
		shown[k.Place] = k
	}

	for _, mc := range m.Connectors {
		k := InspectedConnector{Place: mc.Place(), Type: mc.Type, MaxPowerW: float64(mc.MaxPower)}
		if snap, ok := shown[k.Place]; ok {
			k.State, k.OCPP, k.PowerW, k.MeterWh = snap.State, snap.OCPP, snap.PowerW, snap.MeterWh
			k.CablePlugged, k.TagAccepted, k.TransactionRunning = snap.CablePlugged, snap.TagAccepted, snap.TransactionRunning
			k.CableLocked = snap.CableLocked
			k.Fault = snap.Fault
		}
		if ks, ok := saved[mc.ID]; ok {
			k.Unavailable = ks.Inoperative || details.State.Inoperative || details.State.EVSEUnavailable[k.EVSE]
			if ks.EV != nil {
				k.EV = &InspectedEV{
					SoC:       ks.EV.SoC,
					TargetSoC: ks.EV.Params.TargetSoC,
					BatteryWh: ks.EV.Params.BatteryWh,
					MaxPowerW: ks.EV.Params.MaxPowerW,
				}
				if snap, ok := shown[k.Place]; ok && snap.SoC != nil {
					k.EV.SoC = *snap.SoC
				}
			}
			// A transaction in the saved state of a stopped charger was cut
			// short; it ends when the charger starts.
			if ks.Tx != nil && now.Powered {
				tx := native.Transactions[ks.Tx.Ref]
				k.Transaction = &InspectedTransaction{ID: tx.ID, DisplayID: tx.DisplayID, IDTag: ks.Tx.IDTag, TagType: ks.Tx.TagType, ParentIDTag: tx.ParentIDTag}
				if !ks.Tx.StartedAt.IsZero() {
					k.Transaction.StartedAt = ks.Tx.StartedAt.Format(time.RFC3339)
				}
			}
		}
		view.Connectors = append(view.Connectors, k)
	}
	return view
}

// DeclaredView is the declared state of a charger as inspect shows it, or
// nil when nothing is declared.
func DeclaredView(d *charger.Declared, m *model.Model) *InspectedDeclared {
	if d.Empty() {
		return nil
	}
	view := &InspectedDeclared{Connection: d.Connection, Fault: d.Fault, FaultDeclared: d.FaultDeclared}
	for _, dk := range d.Connectors {
		k := InspectedDeclaredConnector{ID: dk.NativeID(m), Place: dk.Place, Fault: dk.Fault}
		if k.ID == 0 {
			view.Fault, view.FaultDeclared = dk.Fault, true
			continue
		}
		k.OCPP = &charger.ConnectorOCPP{ConnectorID: k.ID}
		if mc := m.Connector(k.ID); mc != nil {
			k.Place = mc.Place()
		}
		if dk.EV != nil {
			k.EV = dk.EV.Preset
			if dk.EV.Renew > 0 {
				k.Renew = dk.EV.Renew.String()
			}
		}
		view.Connectors = append(view.Connectors, k)
	}
	return view
}
