package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/buildinfo"
	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/operations"
)

// inspection is everything "plugyard inspect" shows about a charger.
type inspection struct {
	Site          string `json:"site"`
	Name          string `json:"name"`
	ChargePointID string `json:"chargePointId"`
	// Connection is "stopped" for a charger that is powered off.
	Connection  string        `json:"state"`
	OCPP        inspectedOCPP `json:"ocpp"`
	Unavailable bool          `json:"unavailable,omitempty"`
	CSMSURL     string        `json:"csmsUrl"`

	Model inspectedModel `json:"model"`
	// Declared is the state the site file says the charger is in each time
	// it powers on, when it declares any.
	Declared   *inspectedDeclared   `json:"declared,omitempty"`
	Connectors []inspectedConnector `json:"connectors"`
	// Fault is a fault of the charger as a whole.
	Fault            *charger.Fault     `json:"fault,omitempty"`
	ChargingProfiles []inspectedProfile `json:"chargingProfiles"`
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

type inspectedOCPP struct {
	charger.ChargerOCPP
	Configuration []charger.ConfigKey `json:"configuration"`
}

// inspectedDeclared is a charger's declared state.
type inspectedDeclared struct {
	// Connection is "offline" or "stopped" when the file declares one.
	Connection    string                       `json:"connection,omitempty"`
	Connectors    []inspectedDeclaredConnector `json:"connectors,omitempty"`
	Fault         *charger.Fault               `json:"fault,omitempty"`
	FaultDeclared bool                         `json:"faultDeclared,omitempty"`
}

type inspectedDeclaredConnector struct {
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

type inspectedModel struct {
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

type inspectedConnector struct {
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
	EV          *inspectedEV          `json:"ev,omitempty"`
	Transaction *inspectedTransaction `json:"transaction,omitempty"`
}

type inspectedEV struct {
	// SoC and TargetSoC run from 0 to 1.
	SoC       float64 `json:"soc"`
	TargetSoC float64 `json:"targetSoc"`
	BatteryWh float64 `json:"batteryWh"`
	// MaxPowerW is zero for an EV with no limit of its own.
	MaxPowerW float64 `json:"maxPowerW"`
}

type inspectedProfile struct {
	ID       int    `json:"-"`
	Purpose  string `json:"-"`
	Kind     string `json:"-"`
	Priority int    `json:"-"`
	Periods  string `json:"-"`
	model.Place
	OCPP    *charger.ConnectorOCPP `json:"ocpp,omitempty"`
	Profile json.RawMessage        `json:"profile"`
}

type inspectedTransaction struct {
	ID          json.RawMessage `json:"id"`
	DisplayID   string          `json:"-"`
	IDTag       string          `json:"idTag"`
	TagType     string          `json:"type"`
	ParentIDTag string          `json:"parentIdTag,omitempty"`
	StartedAt   string          `json:"startedAt,omitempty"`
}

func newInspect() *cobra.Command {
	var (
		siteName string
		format   string
	)

	cmd := &cobra.Command{
		Use:   "inspect <charger>",
		Short: "Show everything about one charger",
		Long: "Show the full state of one charger, named by its charge point ID or its\n" +
			"name: its model, connectors, EVs and transactions, the charging profiles\n" +
			"the CSMS installed, every configuration key, and the messages it still\n" +
			"owes the CSMS. It works for a stopped charger too, from its saved state.\n" +
			"A password is never shown.",
		Example: "  plugyard inspect CP-1\n" +
			"  plugyard inspect brisk_volt --format json",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format); err != nil {
				return err
			}
			if operations.IsPattern(args[0]) {
				return &UsageError{Err: fmt.Errorf("inspect shows one charger, so %q cannot be a pattern", args[0])}
			}
			view, err := inspectOne(cmd.Context(), siteName, args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if format == formatJSON {
				return json.NewEncoder(out).Encode(view)
			}
			writeInspection(out, view)
			return nil
		},
	}

	cmd.Flags().StringVarP(&siteName, "site", "s", "", "only look at chargers of this site")
	addFormatFlag(cmd, &format)
	return cmd
}

// inspectOne finds the charger an argument names and returns everything
// known about it.
func inspectOne(ctx context.Context, siteName, arg string) (inspection, error) {
	var none inspection
	w, err := operations.Open(ctx, siteName)
	if err != nil {
		return none, err
	}
	defer w.Close()
	targets, err := w.Match(arg, nil)
	if err != nil {
		return none, err
	}
	if len(targets) == 0 {
		return none, operations.NoMatch(arg)
	}
	t := targets[0]

	var details control.Inspection
	if t.Client != nil {
		if details, err = t.Client.Inspect(ctx, t.State.ChargePointID); err != nil {
			return none, fmt.Errorf("site %q did not answer: %w", t.State.Site, err)
		}
	} else {
		for _, s := range w.Saved {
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
func inspect(now control.ChargerState, details control.Inspection) inspection {
	// A charger that is powered off is shown as it will start: in its
	// declared state, where it has one.
	if !now.Powered {
		details.State = details.Declared.Over(details.State, details.Model)
	}
	m := details.Model
	voltage, phases := m.Supply()
	view := inspection{
		Site:          now.Site,
		Name:          now.Name,
		ChargePointID: now.ChargePointID,
		Connection:    now.Connection,
		OCPP:          inspectedOCPP{ChargerOCPP: now.OCPP, Configuration: charger.Configuration(m, details.State)}, Unavailable: now.Unavailable,
		CSMSURL: details.CSMSURL,
		Model: inspectedModel{
			Vendor: m.Vendor, Model: m.Name, Firmware: m.Firmware, OCPP: m.OCPPVersion(),
			Voltage: voltage, Phases: phases, OnEvFull: m.OnEvFull, StartOn: m.StartOn,
		},
		ChargingProfiles: []inspectedProfile{},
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
	view.Declared = declaredView(details.Declared, m)

	saved := map[int]charger.ConnectorState{}
	native := charger.ReadProtocol(m, details.State)
	if st := details.State; st != nil {
		view.Fault = st.Fault
		// A firmware update replaces the firmware the model came with.
		if version := charger.InstalledFirmware(st); version != "" {
			view.Model.Firmware = version
		}
		for _, profile := range native.Profiles {
			p := inspectedProfile{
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
		k := inspectedConnector{Place: mc.Place(), Type: mc.Type, MaxPowerW: float64(mc.MaxPower)}
		if snap, ok := shown[k.Place]; ok {
			k.State, k.OCPP, k.PowerW, k.MeterWh = snap.State, snap.OCPP, snap.PowerW, snap.MeterWh
			k.CablePlugged, k.TagAccepted, k.TransactionRunning = snap.CablePlugged, snap.TagAccepted, snap.TransactionRunning
			k.CableLocked = snap.CableLocked
			k.Fault = snap.Fault
		}
		if ks, ok := saved[mc.ID]; ok {
			k.Unavailable = ks.Inoperative || details.State.Inoperative || details.State.EVSEUnavailable[k.EVSE]
			if ks.EV != nil {
				k.EV = &inspectedEV{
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
				k.Transaction = &inspectedTransaction{ID: tx.ID, DisplayID: tx.DisplayID, IDTag: ks.Tx.IDTag, TagType: ks.Tx.TagType, ParentIDTag: tx.ParentIDTag}
				if !ks.Tx.StartedAt.IsZero() {
					k.Transaction.StartedAt = ks.Tx.StartedAt.Format(time.RFC3339)
				}
			}
		}
		view.Connectors = append(view.Connectors, k)
	}
	return view
}

func writeInspection(w io.Writer, v inspection) {
	p := newPalette(w)
	section := func(title string) { fmt.Fprintf(w, "\n%s\n", p.bold(title)) }

	fmt.Fprintf(w, "%s\n", p.bold(v.ChargePointID))
	head := [][]cell{
		{plain("  Name"), plain(v.Name)},
		{plain("  Site"), plain(v.Site)},
		{plain("  State"), {plain: v.Connection, rendered: p.connection(v.Connection)}},
		{plain("  CSMS"), plain(v.CSMSURL)},
		{plain("  Model"), plain(fmt.Sprintf("%s %s, firmware %s", v.Model.Vendor, v.Model.Model, v.Model.Firmware))},
		{plain("  OCPP"), plain(v.Model.OCPP)},
		{plain("  Supply"), plain(fmt.Sprintf("%s V, %s", strconv.FormatFloat(v.Model.Voltage, 'f', -1, 64), countPhases(v.Model.Phases)))},
		{plain("  Behavior"), plain(fmt.Sprintf("starts on %s; when the EV is full: %s", v.Model.StartOn, v.Model.OnEvFull))},
		{plain("  Messages"), plain(fmt.Sprintf("%d sent, %d received since power-on", v.MessagesSent, v.MessagesReceived))},
	}
	if v.Declared != nil {
		head = append(head, []cell{plain("  Declared"), plain(describeDeclared(v.Declared))})
	}
	if v.OCPP.BootStatus != "" {
		head = append(head, []cell{plain("  Boot"), plain(v.OCPP.BootStatus)})
	}
	if v.Unavailable {
		head = append(head, []cell{plain("  Unavailable"), plain("yes")})
	}
	if v.Fault != nil {
		head = append(head, []cell{plain("  Fault"), {plain: describeFault(v.Fault), rendered: p.red(describeFault(v.Fault))}})
	}
	writeTable(w, head)

	section("Connectors")
	for _, k := range v.Connectors {
		status := k.State
		if k.OCPP.ErrorCode != "" {
			status += "(" + k.OCPP.ErrorCode + ")"
		}
		fmt.Fprintf(w, "  %d  %s, %s  %s  %s now, meter %d Wh\n", k.OCPP.ConnectorID, k.Type, model.Power(k.MaxPowerW), p.status(status), formatKilo(k.PowerW, "kW"), int(k.MeterWh))
		fmt.Fprintf(w, "       OCPP status %s, cable plugged %t, tag accepted %t, transaction running %t\n", k.OCPP.Status, k.CablePlugged, k.TagAccepted, k.TransactionRunning)
		if k.Fault != nil {
			fmt.Fprintf(w, "       fault: %s\n", describeFault(k.Fault))
		}
		if k.Unavailable {
			fmt.Fprintf(w, "       made unavailable by the CSMS\n")
		}
		if ev := k.EV; ev != nil {
			limit := "no power limit of its own"
			if ev.MaxPowerW > 0 {
				limit = "accepts up to " + model.Power(ev.MaxPowerW).String()
			}
			fmt.Fprintf(w, "       EV: %.0f%% of %s kWh, charging to %.0f%%, %s\n", ev.SoC*100,
				strconv.FormatFloat(ev.BatteryWh/1000, 'f', -1, 64), ev.TargetSoC*100, limit)
		}
		if tx := k.Transaction; tx != nil {
			id := "not yet confirmed by the CSMS"
			if tx.DisplayID != "" {
				id = tx.DisplayID
			}
			line := fmt.Sprintf("       transaction: %s, tag %s (%s)", id, tx.IDTag, tx.TagType)
			if tx.StartedAt != "" {
				line += ", started " + tx.StartedAt
			}
			fmt.Fprintln(w, line)
		}
	}

	section("Charging profiles")
	if len(v.ChargingProfiles) == 0 {
		fmt.Fprintln(w, "  none")
	}
	for _, ip := range v.ChargingProfiles {
		where := "whole charger"
		if ip.OCPP != nil {
			where = "connector " + strconv.Itoa(ip.OCPP.ConnectorID)
		} else if ip.Place.EVSE != 0 {
			where = "EVSE " + strconv.Itoa(ip.Place.EVSE)
		}
		fmt.Fprintf(w, "  %d  %s, %s, stack level %d, %s: %s\n", ip.ID, where, ip.Purpose, ip.Priority, ip.Kind, ip.Periods)
	}

	section("Queued for the CSMS")
	if len(v.QueuedMessages) == 0 {
		fmt.Fprintln(w, "  nothing")
	} else {
		fmt.Fprintf(w, "  %s\n", strings.Join(v.QueuedMessages, ", "))
	}

	if len(v.AuthorizationCache) > 0 {
		section("Authorization cache")
		var rows [][]cell
		for _, tag := range sortedKeys(v.AuthorizationCache) {
			rows = append(rows, []cell{plain("  " + tag), plain(v.AuthorizationCache[tag].Status)})
		}
		writeTable(w, rows)
	}

	section("Settings")
	for _, name := range sortedKeys(v.Settings) {
		fmt.Fprintf(w, "  %s  %v\n", name, v.Settings[name])
	}
	section("OCPP configuration")
	var rows [][]cell
	for _, key := range v.OCPP.Configuration {
		row := []cell{plain("  " + key.Key), plain(key.Value)}
		if key.Readonly {
			row = append(row, plain("read-only"))
		}
		rows = append(rows, row)
	}
	writeTable(w, rows)
}

// describeDeclared puts a declared state in words, such as "offline,
// connector 1 with EV compact".
func describeDeclared(d *inspectedDeclared) string {
	var parts []string
	if d.Connection != "" {
		parts = append(parts, d.Connection)
	}
	if d.Fault != nil {
		parts = append(parts, "the charger with fault "+describeFault(d.Fault))
	} else if d.FaultDeclared {
		parts = append(parts, "the charger with no fault")
	}
	for _, k := range d.Connectors {
		what := "connector " + strconv.Itoa(k.ID)
		if k.ID == 0 {
			what = "the charger"
		}
		ev := k.EV
		if k.Renew != "" {
			ev += " (renewed after " + k.Renew + ")"
		}
		switch {
		case k.EV != "" && k.Fault != nil:
			what += " with EV " + ev + " and fault " + describeFault(k.Fault)
		case k.EV != "":
			what += " with EV " + ev
		case k.Fault != nil:
			what += " with fault " + describeFault(k.Fault)
		case k.ID == 0:
			what += " with no fault"
		default:
			what += " with nothing plugged in"
		}
		parts = append(parts, what)
	}
	return strings.Join(parts, ", ")
}

// declaredView is the declared state of a charger as inspect shows it, or
// nil when nothing is declared.
func declaredView(d *charger.Declared, m *model.Model) *inspectedDeclared {
	if d.Empty() {
		return nil
	}
	view := &inspectedDeclared{Connection: d.Connection, Fault: d.Fault, FaultDeclared: d.FaultDeclared}
	for _, dk := range d.Connectors {
		k := inspectedDeclaredConnector{ID: dk.NativeID(m), Place: dk.Place, Fault: dk.Fault}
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

func describeFault(f *charger.Fault) string {
	text := f.Kind
	if text == "" {
		text = f.Code
	}
	if f.Info != "" {
		text += ", " + f.Info
	}
	if f.VendorCode != "" {
		text += " (vendor code " + f.VendorCode + ")"
	}
	return text
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func countPhases(n int) string {
	if n == 1 {
		return "1 phase"
	}
	return fmt.Sprintf("%d phases", n)
}

// infoView is what "plugyard info" shows.
type infoView struct {
	Version string   `json:"version"`
	OCPP    []string `json:"ocpp"`
	// Go is the version of Go plugyard was built with, and OS and Arch the
	// system it was built for. They matter when a problem is reported.
	Go            string     `json:"go"`
	OS            string     `json:"os"`
	Arch          string     `json:"arch"`
	DataDirectory string     `json:"dataDirectory"`
	Sites         []infoSite `json:"sites"`
	API           apiStatus  `json:"api"`
	Warnings      []string   `json:"warnings"`
}

type infoSite struct {
	siteRow
	// Powered is the number of chargers that are powered on.
	Powered int `json:"powered"`
}

func newInfo() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "info",
		Short: "Show local sites, the API, and build details",
		Long: "Show local sites, the data directory, API status, and warnings. The output\n" +
			"includes the Plugyard version, supported OCPP versions, and build details.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkFormat(format); err != nil {
				return err
			}
			w, err := operations.Open(cmd.Context(), "")
			if err != nil {
				return err
			}
			defer w.Close()

			status, _ := readAPIStatus(cmd.Context(), w.Dir)
			view := infoView{
				API: status, Warnings: status.warnings(),
				Version: buildinfo.Version(), OCPP: charger.ReportedVersions(),
				Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
				DataDirectory: w.Dir, Sites: []infoSite{},
			}
			powered := map[string]int{}
			for _, client := range w.Clients {
				powered[client.Info.Site] = client.Info.Powered
			}
			counts := map[string]int{}
			for _, row := range siteRows(w, true) {
				view.Sites = append(view.Sites, infoSite{siteRow: row, Powered: powered[row.Site]})
				counts[row.Status]++
			}

			out := cmd.OutOrStdout()
			if format == formatJSON {
				return json.NewEncoder(out).Encode(view)
			}
			fmt.Fprintf(out, "Version:         %s\n", view.Version)
			fmt.Fprintf(out, "OCPP:            %s (JSON over WebSocket)\n", strings.Join(charger.ProtocolVersions(), ", "))
			fmt.Fprintf(out, "Built with:      %s, for %s/%s\n", view.Go, view.OS, view.Arch)
			fmt.Fprintf(out, "Data directory:  %s\n", view.DataDirectory)
			fmt.Fprintf(out, "Sites:           %d running, %d stopped, %d down\n", counts[siteRunning], counts[siteStopped], counts[siteDown])
			if status.Running {
				transport := "HTTP"
				if status.TLS {
					transport = "HTTPS"
				}
				fmt.Fprintf(out, "API:             running at %s (%s, %s)\n", status.URL, transport, status.authSummary())
			} else {
				fmt.Fprintln(out, "API:             stopped")
			}
			if len(view.Sites) > 0 {
				fmt.Fprintln(out)
				p := newPalette(out)
				table := [][]cell{{plain("SITE"), plain("STATUS"), plain("CHARGERS"), plain("POWERED ON"), plain("PROCESS"), plain("CSMS")}}
				for _, s := range view.Sites {
					status := cell{plain: s.Status, rendered: s.Status}
					process := "-"
					if s.Status == siteRunning {
						status.rendered = p.green(s.Status)
						process = strconv.Itoa(s.PID)
					}
					table = append(table, []cell{
						plain(s.Site), status, plain(strconv.Itoa(s.Chargers)), plain(strconv.Itoa(s.Powered)),
						plain(process), plain(strings.Join(s.CSMS, ", ")),
					})
				}
				writeTable(out, table)
			}
			if len(view.Warnings) > 0 {
				fmt.Fprintln(out)
				for _, warning := range view.Warnings {
					fmt.Fprintln(out, "WARNING:", warning)
				}
			}
			return nil
		},
	}
	addFormatFlag(cmd, &format)
	return cmd
}
