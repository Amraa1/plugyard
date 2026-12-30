package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/operations"
)

const (
	formatTable = "table"
	formatJSON  = "json"
)

// addFormatFlag adds --format to a command that can print JSON.
func addFormatFlag(cmd *cobra.Command, format *string) {
	cmd.Flags().StringVar(format, "format", formatTable, `output format: "table" or "json" (one object per line)`)
}

func checkFormat(format string) error {
	if format != formatTable && format != formatJSON {
		return &UsageError{Err: fmt.Errorf("unknown format %q: want %q or %q", format, formatTable, formatJSON)}
	}
	return nil
}

func newPs() *cobra.Command {
	var (
		all      bool
		siteName string
		format   string
	)

	cmd := &cobra.Command{
		Use:   "ps",
		Short: "List running chargers",
		Long: "List running chargers with their name, site, charger state and EVSE states.\n" +
			"A state follows its connector number, or for OCPP 2.0.1 its EVSE and connector,\n" +
			"such as 2/1:charging for connector 1 of EVSE 2.\n" +
			"With -a, stopped chargers show the states they will start in. JSON includes\n" +
			"the native connector address and status under ocpp.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkFormat(format); err != nil {
				return err
			}
			w, err := operations.Open(cmd.Context(), siteName)
			if err != nil {
				return err
			}
			defer w.Close()

			chargers := w.Chargers(all)
			out := cmd.OutOrStdout()
			if format == formatJSON {
				return writeJSONLines(out, chargers)
			}
			writePsTable(out, chargers)
			return nil
		},
	}

	cmd.Flags().BoolVarP(&all, "all", "a", false, "include stopped chargers")
	cmd.Flags().StringVarP(&siteName, "site", "s", "", "only show chargers of this site")
	addFormatFlag(cmd, &format)
	return cmd
}

func writePsTable(w io.Writer, chargers []control.ChargerState) {
	p := newPalette(w)
	rows := [][]cell{{
		plain("CHARGE POINT ID"), plain("NAME"), plain("SITE"), plain("STATE"), plain("CONNECTORS"),
	}}
	showFault, showUnavailable := false, false
	for _, c := range chargers {
		showFault = showFault || c.Fault != nil
		showUnavailable = showUnavailable || c.Unavailable
	}
	if showFault {
		rows[0] = append(rows[0], plain("CHARGER FAULT"))
	}
	if showUnavailable {
		rows[0] = append(rows[0], plain("UNAVAILABLE"))
	}
	for _, c := range chargers {
		var plainParts, coloredParts []string
		for _, k := range c.Connectors {
			detail := ""
			if k.OCPP.ErrorCode != "" {
				detail = "(" + k.OCPP.ErrorCode + ")"
			}
			address := strconv.Itoa(k.OCPP.ConnectorID)
			// OCPP 2.0.1 numbers connectors within their EVSE.
			if k.OCPP.EVSEID != 0 {
				address = fmt.Sprintf("%d/%d", k.OCPP.EVSEID, k.OCPP.ConnectorID)
			}
			plainParts = append(plainParts, address+":"+k.State+detail)
			coloredParts = append(coloredParts, address+":"+p.status(k.State+detail))
		}
		row := []cell{
			plain(c.ChargePointID),
			plain(c.Name),
			plain(c.Site),
			{plain: c.Connection, rendered: p.connection(c.Connection)},
			{plain: strings.Join(plainParts, " "), rendered: strings.Join(coloredParts, " ")},
		}
		if showFault {
			fault := ""
			if c.Fault != nil {
				fault = describeFault(c.Fault)
			}
			row = append(row, plain(fault))
		}
		if showUnavailable {
			unavailable := ""
			if c.Unavailable {
				unavailable = "yes"
			}
			row = append(row, plain(unavailable))
		}
		rows = append(rows, row)
	}
	writeTable(w, rows)
}

// writeJSONLines prints each item as one JSON object on its own line.
func writeJSONLines[T any](w io.Writer, items []T) error {
	enc := json.NewEncoder(w)
	for _, item := range items {
		if err := enc.Encode(item); err != nil {
			return err
		}
	}
	return nil
}
