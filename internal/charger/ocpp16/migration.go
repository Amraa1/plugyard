package ocpp16

import (
	"encoding/json"

	model "github.com/Amraa1/plugyard/internal/model/definition"
)

// legacyState is the saved OCPP 1.6 charger before the adapter record existed.
type legacyState struct {
	State
	recoveryState
	OCPPConfig map[string]string `json:"ocppConfig,omitempty"`
	Connectors []legacyConnector `json:"connectors"`
}

type legacyConnector struct {
	ConnectorState
	Tx *legacyTransaction `json:"tx,omitempty"`
}

type legacyTransaction struct {
	TxState
	IDTag string `json:"idTag"`
	transactionRecovery
}

// UpgradeTopology converts the v1 storage layout to the addresses and fault
// kinds introduced in v2, before separating the recovery record.
func UpgradeTopology(data []byte) ([]byte, error) {
	var old legacyState
	if err := json.Unmarshal(data, &old); err != nil {
		return nil, err
	}
	old.Settings, old.OCPPConfig = SplitConfiguration(old.Config)
	old.Config = nil
	old.Fault = normalizeLegacyFault(old.Fault)
	connectors := make([]legacyConnector, 0, len(old.Connectors))
	for _, k := range old.Connectors {
		k.Fault = normalizeLegacyFault(k.Fault)
		if k.ID == 0 {
			if old.Fault == nil {
				old.Fault = k.Fault
			}
			old.Inoperative = old.Inoperative || k.Inoperative
			continue
		}
		k.Place, k.ID = model.Place{EVSE: k.ID, Connector: 1}, 0
		connectors = append(connectors, k)
	}
	old.Connectors = connectors
	return json.Marshal(old)
}

func normalizeLegacyFault(f *Fault) *Fault {
	if f == nil {
		return nil
	}
	fault, err := NormalizeFault(*f)
	if err != nil {
		return f
	}
	return &fault
}

// UpgradeRecovery converts the v2 row into a core checkpoint and an opaque
// 1.6 recovery record while preserving the ordering and references of its outbox.
func UpgradeRecovery(m *model.Model, data []byte) ([]byte, error) {
	var old legacyState
	if err := json.Unmarshal(data, &old); err != nil {
		return nil, err
	}
	st, recovery := old.State, old.recoveryState
	st.Settings, recovery.Config = SplitConfiguration(mergeConfiguration(old.Config, old.Settings, old.OCPPConfig))
	for _, k := range old.Connectors {
		facts := k.ConnectorState
		if k.Tx != nil {
			tx := k.Tx.TxState
			tx.IDTag = k.Tx.IDTag
			facts.Tx = &tx
			if recovery.Transactions == nil {
				recovery.Transactions = map[int]transactionRecovery{}
			}
			recovery.Transactions[tx.Ref] = k.Tx.transactionRecovery
		}
		st.Connectors = append(st.Connectors, facts)
	}
	for _, profile := range recovery.Profiles {
		st.Profiles = append(st.Profiles, normalizeProfile(m, profile))
	}
	st.Adapter = recovery.record()
	return json.Marshal(st)
}
