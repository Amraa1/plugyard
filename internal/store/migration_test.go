package store

import (
	"database/sql"
	"testing"

	"github.com/Amraa1/plugyard/internal/model"
)

func TestOpenMigratesV1SavedSite(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", Path(dir, "yard"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		PRAGMA user_version = 1;
		CREATE TABLE meta (id INTEGER PRIMARY KEY, data TEXT NOT NULL);
		INSERT INTO meta VALUES (1, '{"name":"yard"}');
		CREATE TABLE chargers (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, power INTEGER NOT NULL, spec TEXT NOT NULL, state TEXT);
		INSERT INTO chargers VALUES ('CP-1', 'charger', 1,
			'{"model":{"Vendor":"Acme","Name":"FastOne","Firmware":"1.0","Connectors":[{"ID":1,"Type":"CCS2","MaxPower":50000},{"ID":2,"Type":"CHAdeMO","MaxPower":50000}],"Config":{"ConnectionTimeOut":"90"}},"csmsUrl":"ws://localhost/ocpp","declared":{"connectors":[{"id":0,"fault":{"code":"InternalError"}}]}}',
			'{"savedAt":"2026-01-02T12:00:00Z","config":{"HeartbeatInterval":"120","VendorKey":"green"},"connectors":[{"id":0,"inoperative":true,"fault":{"code":"GroundFailure"}},{"id":1,"meterWh":1050},{"id":2,"meterWh":2400,"ev":{"soc":0.5},"tx":{"ref":1,"id":7,"idTag":"TAG"}}],"outbox":[{"action":"MeterValues","payload":{"connectorId":2,"transactionId":7,"meterValue":[]}}],"nextTxRef":1}');
		INSERT INTO chargers VALUES ('SPARE', 'spare', 0, '{"model":null}', NULL);
	`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	// Reopening twice also checks that conversion is applied only once.
	for range 2 {
		st, err := OpenExisting(dir, "yard")
		if err != nil {
			t.Fatal(err)
		}
		site, err := st.Load()
		var version int
		versionErr := st.db.QueryRow("PRAGMA user_version").Scan(&version)
		st.Close()
		if err != nil || versionErr != nil || version != 2 || len(site.Chargers) != 2 {
			t.Fatalf("saved site = %+v, SQLite version %d, load error %v, version error %v", site, version, err, versionErr)
		}
		c := site.Chargers[0]
		if c.Name != "charger" || !c.Power || !c.Spec.Declared.FaultDeclared || c.Spec.Declared.Fault.Kind != "internal-error" {
			t.Errorf("saved spec = %+v", c)
		}
		if m := c.Spec.Model; len(m.EVSEs) != 2 || m.Settings["connectionTimeout"] != "90" || m.Config != nil {
			t.Errorf("saved model = %+v", m)
		}
		s := c.State
		if !s.Inoperative || s.Fault.Kind != "ground-failure" || s.Settings["heartbeatInterval"] != "120" || s.OCPPConfig["VendorKey"] != "green" || s.Config != nil {
			t.Errorf("saved charger state = %+v", s)
		}
		if len(s.Connectors) != 2 || s.Connectors[0].Place != (model.Place{EVSE: 1, Connector: 1}) {
			t.Fatalf("saved connectors = %+v", s.Connectors)
		}
		k := s.Connectors[1]
		if k.Place != (model.Place{EVSE: 2, Connector: 1}) || k.MeterWh != 2400 || k.EV == nil || k.EV.SoC != 0.5 || k.Tx == nil || k.Tx.ID != 7 {
			t.Errorf("saved connector = %+v", k)
		}
		if len(s.Outbox) != 1 || s.Outbox[0].Action != "MeterValues" || site.Chargers[1].State != nil {
			t.Errorf("outbox = %+v, spare state = %+v", s.Outbox, site.Chargers[1].State)
		}
	}
}
