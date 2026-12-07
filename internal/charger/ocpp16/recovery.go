package ocpp16

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

type recoveryState struct {
	Config       map[string]string           `json:"config,omitempty"`
	Outbox       []QueuedMessage             `json:"outbox,omitempty"`
	NextTxRef    int                         `json:"nextTxRef,omitempty"`
	AuthCache    map[string]v16.IDTagInfo    `json:"authCache,omitempty"`
	Profiles     []InstalledProfile          `json:"profiles,omitempty"`
	Transactions map[int]transactionRecovery `json:"transactions,omitempty"`
}

type transactionRecovery struct {
	ID          int             `json:"id,omitempty"`
	ParentIDTag string          `json:"parentIdTag,omitempty"`
	Begin       *v16.MeterValue `json:"begin,omitempty"`
}

func (r recoveryState) record() *core.AdapterState {
	// Accepted profiles and meter values only contain finite numbers, and
	// queued messages are already JSON. This record is always serializable.
	data, err := json.Marshal(r)
	if err != nil {
		panic(fmt.Sprintf("encode OCPP 1.6 recovery data: %v", err))
	}
	return &core.AdapterState{Version: model.OCPP16, Data: data}
}

func hasRecovery(st *State) bool {
	return st != nil && st.Adapter != nil && st.Adapter.Version == Protocol.Version
}

func recoverAdapter(st *State) (recoveryState, error) {
	if !hasRecovery(st) {
		return recoveryState{}, nil
	}
	data := bytes.TrimSpace(st.Adapter.Data)
	if len(data) == 0 || data[0] != '{' {
		return recoveryState{}, errors.New("the adapter record must be a JSON object")
	}
	var recovery recoveryState
	if err := json.Unmarshal(data, &recovery); err != nil {
		return recoveryState{}, err
	}
	return recovery, nil
}

// ReadProtocol projects the stored adapter data used by inspect.
func ReadProtocol(m *model.Model, st *State) core.ProtocolReadings {
	recovery, _ := recoverAdapter(st)
	var out core.ProtocolReadings
	if len(recovery.AuthCache) > 0 {
		out.Authorization = make(map[string]core.AuthorizationReading, len(recovery.AuthCache))
		for tag, auth := range recovery.AuthCache {
			view := core.AuthorizationReading{Status: auth.Status, ParentIDTag: auth.ParentIDTag}
			if auth.ExpiryDate != nil {
				view.ExpiryDate, _ = json.Marshal(auth.ExpiryDate)
			}
			out.Authorization[tag] = view
		}
	}
	for _, installed := range recovery.Profiles {
		p := installed.Profile
		view := core.ProfileReading{
			ConnectorID: installed.ConnectorID, ID: p.ChargingProfileID,
			Purpose: p.ChargingProfilePurpose, Kind: p.ChargingProfileKind, Priority: p.StackLevel,
		}
		if mc := m.Connector(installed.ConnectorID); mc != nil {
			view.Place = mc.Place()
		}
		if p.RecurrencyKind != "" {
			view.Kind += " " + p.RecurrencyKind
		}
		var periods []string
		for _, period := range p.ChargingSchedule.ChargingSchedulePeriod {
			periods = append(periods, fmt.Sprintf("%s %s from %ds", strconv.FormatFloat(period.Limit, 'f', -1, 64), p.ChargingSchedule.ChargingRateUnit, period.StartPeriod))
		}
		view.Periods = strings.Join(periods, ", ")
		view.Profile, _ = json.Marshal(p)
		out.Profiles = append(out.Profiles, view)
	}
	for _, q := range recovery.Outbox {
		out.Queued = append(out.Queued, core.QueuedReading{Action: q.Action, TxRef: q.TxRef})
	}
	if len(recovery.Transactions) > 0 {
		out.Transactions = make(map[int]core.TransactionReading, len(recovery.Transactions))
		for ref, tx := range recovery.Transactions {
			id := strconv.Itoa(tx.ID)
			reading := core.TransactionReading{ID: json.RawMessage(id), ParentIDTag: tx.ParentIDTag}
			if tx.ID != 0 {
				reading.DisplayID = id
			}
			out.Transactions[ref] = reading
		}
	}
	return out
}
