package webui

import (
	"net/http"
	"strings"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
)

// chargerDetails names every field that reaches the browser, so that tags,
// configuration values and the full CSMS address stay behind.
type chargerDetails struct {
	Site        string             `json:"site"`
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Power       bool               `json:"power"`
	Connection  string             `json:"connection,omitempty"`
	Boot        string             `json:"boot,omitempty"`
	BootRetryAt string             `json:"bootRetryAt,omitempty"`
	Protocol    string             `json:"protocol"`
	Endpoint    string             `json:"endpoint,omitempty"`
	Vendor      string             `json:"vendor"`
	Model       string             `json:"model"`
	Firmware    string             `json:"firmware"`
	Unavailable bool               `json:"unavailable,omitempty"`
	Fault       *charger.Fault     `json:"fault,omitempty"`
	Connectors  []connectorDetails `json:"connectors"`
}

type connectorDetails struct {
	EVSE      int     `json:"evse"`
	Connector int     `json:"connector"`
	Type      string  `json:"type"`
	MaxPowerW float64 `json:"maxPowerW"`
	// The rest is live, so it is left out while the charger is off.
	State       string              `json:"state,omitempty"`
	Status      string              `json:"status,omitempty"`
	PowerW      *float64            `json:"powerW,omitempty"`
	MeterWh     *float64            `json:"meterWh,omitempty"`
	Unavailable bool                `json:"unavailable,omitempty"`
	Fault       *charger.Fault      `json:"fault,omitempty"`
	EV          *evDetails          `json:"ev,omitempty"`
	Transaction *transactionDetails `json:"transaction,omitempty"`
}

type evDetails struct {
	SoC       float64 `json:"soc"`
	TargetSoC float64 `json:"targetSoc"`
}

type transactionDetails struct {
	// In OCPP 1.6 the CSMS assigns the ID, so an offline charger has none yet.
	ID        string `json:"id,omitempty"`
	StartedAt string `json:"startedAt,omitempty"`
}

func serveCharger(w http.ResponseWriter, r *http.Request) {
	dir, err := datadir.Path()
	if err != nil {
		writeFailure(w, err)
		return
	}
	query := r.URL.Query()
	found, err := operations.ObserveCharger(r.Context(), dir, operations.ChargerRef{
		Site: query.Get("site"), ChargePointID: query.Get("id"),
	})
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, details(found))
}

func details(c operations.Inspection) chargerDetails {
	d := chargerDetails{
		Site: c.Site, ID: c.ChargePointID, Name: c.Name, Power: c.Powered, Protocol: c.Model.OCPP,
		Endpoint: operations.PublicEndpoint(c.CSMSURL), Vendor: c.Model.Vendor, Model: c.Model.Model, Firmware: c.Model.Firmware,
		Connectors: []connectorDetails{},
	}
	if c.Powered {
		d.BootRetryAt = c.OCPP.BootRetryAt
		d.Connection, d.Boot, d.Unavailable, d.Fault = c.Connection, c.OCPP.BootStatus, c.Unavailable, c.Fault
	}
	for _, k := range c.Connectors {
		shown := connectorDetails{EVSE: k.EVSE, Connector: k.Connector, Type: k.Type, MaxPowerW: k.MaxPowerW}
		if c.Powered {
			shown.State, shown.Status, shown.PowerW, shown.MeterWh = k.State, k.OCPP.Status, &k.PowerW, &k.MeterWh
			shown.Unavailable, shown.Fault = k.Unavailable, k.Fault
			if k.EV != nil {
				shown.EV = &evDetails{k.EV.SoC, k.EV.TargetSoC}
			}
			if k.Transaction != nil {
				shown.Transaction = &transactionDetails{k.Transaction.DisplayID, k.Transaction.StartedAt}
				if id := strings.Trim(string(k.Transaction.ID), `"`); shown.Transaction.ID == "" && (c.Model.OCPP != "1.6" || id != "0") {
					shown.Transaction.ID = id
				}
			} else if k.TransactionRunning {
				shown.Transaction = &transactionDetails{}
			}
		}
		d.Connectors = append(d.Connectors, shown)
	}
	return d
}
