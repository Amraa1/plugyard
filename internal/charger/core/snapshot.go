package core

import (
	"encoding/json"
	"errors"
	"fmt"

	model "github.com/Amraa1/plugyard/internal/model/definition"
)

// ConnectorOCPP is the adapter's native view of a physical connector.
type ConnectorOCPP struct {
	EVSEID      int    `json:"evseId,omitempty"`
	ConnectorID int    `json:"connectorId"`
	Status      string `json:"status,omitempty"`
	ErrorCode   string `json:"errorCode,omitempty"`
}

// Snapshot is the state of a charger at one moment.
type Snapshot struct {
	ChargePointID string              `json:"chargePointId"`
	Connection    string              `json:"state"`
	Fault         *Fault              `json:"fault,omitempty"`
	Unavailable   bool                `json:"unavailable,omitempty"`
	OCPP          ChargerOCPP         `json:"ocpp"`
	Connectors    []ConnectorSnapshot `json:"connectors"`
	// MessagesSent and MessagesReceived count the OCPP messages since the
	// charger was powered on.
	MessagesSent     int64 `json:"messagesSent"`
	MessagesReceived int64 `json:"messagesReceived"`
}

// ChargerOCPP is the charger-wide information supplied by the adapter.
type ChargerOCPP struct {
	Version    string `json:"version"`
	BootStatus string `json:"bootStatus,omitempty"`
	// BootRetryAt is when a charger that the CSMS did not accept asks again.
	BootRetryAt string `json:"bootRetryAt,omitempty"`
}

// ConnectorSnapshot is the state of a connector at one moment.
type ConnectorSnapshot struct {
	model.Place
	OCPP               ConnectorOCPP `json:"ocpp"`
	State              string        `json:"state"`
	CablePlugged       bool          `json:"cablePlugged,omitempty"`
	CableLocked        bool          `json:"cableLocked,omitempty"`
	TagAccepted        bool          `json:"tagAccepted,omitempty"`
	TransactionRunning bool          `json:"transactionRunning,omitempty"`
	Fault              *Fault        `json:"fault,omitempty"`
	// TransactionID is the adapter's native ID, when known.
	TransactionID json.RawMessage `json:"transactionId,omitempty"`
	PowerW        float64         `json:"powerW"`
	MeterWh       float64         `json:"meterWh"`
	// SoC is the EV's state of charge from 0 to 1, or nil with no EV.
	SoC *float64 `json:"soc,omitempty"`
}

// At selects a connector reading by its EVSE and connector address.
func (s Snapshot) At(evse, connector int) (ConnectorSnapshot, error) {
	if evse == 0 && connector == 0 {
		if len(s.Connectors) == 0 || s.Connectors[0].EVSE != s.Connectors[len(s.Connectors)-1].EVSE {
			return ConnectorSnapshot{}, errors.New("name an EVSE or connector")
		}
		evse = s.Connectors[0].EVSE
	}
	var selected ConnectorSnapshot
	for _, k := range s.Connectors {
		switch {
		case k.EVSE != evse:
			continue
		case connector != 0 && k.Connector == connector:
			return k, nil
		case connector == 0:
			if k.CablePlugged || k.TagAccepted || k.TransactionRunning {
				return k, nil
			}
			if selected.EVSE == 0 {
				selected = k
			}
		}
	}
	if selected.EVSE != 0 {
		return selected, nil
	}
	if connector == 0 {
		return selected, fmt.Errorf("no EVSE %d", evse)
	}
	return selected, fmt.Errorf("no connector %d on EVSE %d", connector, evse)
}

// EVSEStates lists the states derived from the charger's physical facts.
var EVSEStates = []string{"idle", "authorized", "plugged", "started", "charging", "suspended-ev", "suspended-evse", "finished", "faulted", "unavailable"}
