package store

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/model"
)

func migrateChargers(tx *sql.Tx, upgrade func(string, sql.NullString) (string, sql.NullString, error)) error {
	type row struct {
		id    string
		spec  string
		state sql.NullString
	}
	rows, err := tx.Query("SELECT id, spec, state FROM chargers")
	if err != nil {
		return err
	}
	defer rows.Close()
	var saved []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.spec, &r.state); err != nil {
			return err
		}
		saved = append(saved, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, r := range saved {
		spec, state, err := upgrade(r.spec, r.state)
		if err != nil {
			return fmt.Errorf("charger %s: %w", r.id, err)
		}
		if _, err := tx.Exec("UPDATE chargers SET spec = ?, state = ? WHERE id = ?", spec, state, r.id); err != nil {
			return err
		}
	}
	return nil
}

func upgradeTopology(specJSON string, stateJSON sql.NullString) (string, sql.NullString, error) {
	var spec Spec
	if err := json.Unmarshal([]byte(specJSON), &spec); err != nil {
		return "", stateJSON, err
	}
	if m := spec.Model; m != nil {
		m.Upgrade()
		m.Settings, m.OCPPConfig = charger.SplitConfiguration(m, m.Config)
		m.Config = nil
	}
	if declared := spec.Declared; declared != nil {
		var connectors []charger.DeclaredConnector
		for _, k := range declared.Connectors {
			k.Fault = upgradeFault(k.Fault)
			if k.ID == 0 {
				declared.Fault, declared.FaultDeclared = k.Fault, true
				continue
			}
			k.Place, k.ID = model.Place{EVSE: k.ID, Connector: 1}, 0
			connectors = append(connectors, k)
		}
		declared.Connectors = connectors
	}
	specData, err := json.Marshal(spec)
	if err != nil || !stateJSON.Valid {
		return string(specData), stateJSON, err
	}
	stateData, err := charger.UpgradeTopology([]byte(stateJSON.String))
	return string(specData), sql.NullString{String: string(stateData), Valid: true}, err
}

func upgradeRecovery(specJSON string, stateJSON sql.NullString) (string, sql.NullString, error) {
	if !stateJSON.Valid {
		return specJSON, stateJSON, nil
	}
	var spec Spec
	if err := json.Unmarshal([]byte(specJSON), &spec); err != nil {
		return specJSON, stateJSON, err
	}
	data, err := charger.UpgradeRecovery(spec.Model, []byte(stateJSON.String))
	return specJSON, sql.NullString{String: string(data), Valid: true}, err
}

func upgradeFault(f *charger.Fault) *charger.Fault {
	if f == nil {
		return nil
	}
	upgraded, err := charger.NormalizeFault(*f)
	if err != nil {
		return f
	}
	return &upgraded
}
