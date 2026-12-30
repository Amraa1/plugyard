package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/buildinfo"
	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/operations"
)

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
			view, err := operations.Inspect(cmd.Context(), siteName, args[0])
			if err != nil && operations.IsPattern(args[0]) {
				return &UsageError{Err: fmt.Errorf("inspect shows one charger, so %q cannot be a pattern", args[0])}
			}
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

func writeInspection(w io.Writer, v operations.Inspection) {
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
func describeDeclared(d *operations.InspectedDeclared) string {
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
	operations.SiteRow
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
			for _, info := range w.RunningSites() {
				powered[info.Site] = info.Powered
			}
			counts := map[string]int{}
			for _, row := range w.Sites(true) {
				view.Sites = append(view.Sites, infoSite{SiteRow: row, Powered: powered[row.Site]})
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
			fmt.Fprintf(out, "Sites:           %d running, %d stopped, %d down\n", counts[operations.SiteRunning], counts[operations.SiteStopped], counts[operations.SiteDown])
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
					if s.Status == operations.SiteRunning {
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
