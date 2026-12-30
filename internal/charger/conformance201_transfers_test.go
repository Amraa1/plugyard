package charger_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
	ocpp "github.com/lorenzodonini/ocpp-go/ocpp2.0.1"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/availability"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/diagnostics"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/firmware"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/provisioning"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/remotecontrol"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/security"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/transactions"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/types"
)

type transferSecurityHandler = security.CSMSHandler

type transferCSMS201 struct {
	*independent201
	firmware.CSMSHandler
	transferSecurityHandler
	updates        chan firmware.FirmwareStatusNotificationRequest
	logs           chan diagnostics.LogStatusNotificationRequest
	securityEvents chan security.SecurityEventNotificationRequest
}

func TestOCPP201FirmwareRestoreUsesCurrentModelForLegacyCheckpoint(t *testing.T) {
	legacy := charger.State{
		Firmware: "1.0.0",
		Adapter:  &core.AdapterState{Version: "2.0.1", Data: []byte(`{}`)},
	}
	_, _, running := startTransfers201(t, charger.Config{Restore: &legacy})
	if !running.log.has(charger.MessageSent, `"firmwareVersion":"1.4.2"`) {
		t.Fatal("the charger did not boot with the current Chargerfile firmware version")
	}
}

func (s *transferCSMS201) OnSecurityEventNotification(_ string, req *security.SecurityEventNotificationRequest) (*security.SecurityEventNotificationResponse, error) {
	s.securityEvents <- *req
	return &security.SecurityEventNotificationResponse{}, nil
}

func (s *transferCSMS201) OnLogStatusNotification(_ string, req *diagnostics.LogStatusNotificationRequest) (*diagnostics.LogStatusNotificationResponse, error) {
	s.logs <- *req
	return &diagnostics.LogStatusNotificationResponse{}, nil
}

func (s *transferCSMS201) OnFirmwareStatusNotification(_ string, req *firmware.FirmwareStatusNotificationRequest) (*firmware.FirmwareStatusNotificationResponse, error) {
	s.updates <- *req
	return &firmware.FirmwareStatusNotificationResponse{}, nil
}

func startTransfers201(t *testing.T, cfg charger.Config) (ocpp.CSMS, *transferCSMS201, *running) {
	t.Helper()
	m, err := model.Parse([]byte(`vendor: Acme
model: FastOne
firmware: 1.4.2
ocpp: 2.0.1
startOn: plug
evses:
  - id: 1
    maxPower: 50kW
    connectors: [{type: CCS2}]
`))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Model = m
	record := &transferCSMS201{
		independent201: &independent201{
			boots:    make(chan provisioning.BootNotificationRequest, 4),
			statuses: make(chan availability.StatusNotificationRequest, 16),
			events:   make(chan transactions.TransactionEventRequest, 16),
		},
		updates:        make(chan firmware.FirmwareStatusNotificationRequest, 16),
		logs:           make(chan diagnostics.LogStatusNotificationRequest, 16),
		securityEvents: make(chan security.SecurityEventNotificationRequest, 8),
	}
	server := ocpp.NewCSMS(nil, nil)
	server.SetProvisioningHandler(record)
	server.SetAvailabilityHandler(record)
	server.SetFirmwareHandler(record)
	server.SetDiagnosticsHandler(record)
	server.SetSecurityHandler(record)
	server.SetTransactionsHandler(record)
	port := freePort(t)
	go server.Start(port, "/{ws}")
	t.Cleanup(server.Stop)
	cfg.ID, cfg.CSMS.URL = "CP-1", fmt.Sprintf("ws://127.0.0.1:%d", port)
	charger := powerOn(t, cfg)
	receive201(t, record.boots)
	receive201(t, record.statuses)
	return server, record, charger
}

func TestOCPP201DiagnosticsUpload(t *testing.T) {
	type receivedUpload struct{ method, target, body string }
	files := make(chan receivedUpload, 2)
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/redirect" {
			http.Redirect(w, req, "/rewritten", http.StatusFound)
			return
		}
		if req.URL.Path == "/rewritten" {
			t.Errorf("the upload followed a redirect that changed PUT to %s", req.Method)
			w.WriteHeader(http.StatusOK)
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}
		files <- receivedUpload{req.Method, req.URL.RequestURI(), string(body)}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(destination.Close)
	from := time.Date(2026, 12, 8, 6, 15, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	const logLine = "charging at 35 kW\n"
	server, record, _ := startTransfers201(t, charger.Config{Diagnostics: func(oldest, latest time.Time) ([]byte, error) {
		if !oldest.Equal(from) || !latest.Equal(to) {
			return nil, fmt.Errorf("unexpected log range %s to %s", oldest, latest)
		}
		return []byte(logLine), nil
	}})
	for i, path := range []string{"/logs/", "/files/object%2Fkey?token=abc%2Bdef"} {
		id := 90 + i
		response := response201(t, func(reply func(*diagnostics.GetLogResponse, error)) error {
			return server.GetLog("CP-1", reply, "DiagnosticsLog", id, diagnostics.LogParameters{
				RemoteLocation: destination.URL + path, OldestTimestamp: types.NewDateTime(from), LatestTimestamp: types.NewDateTime(to),
			})
		})
		if response.Status != "Accepted" || response.Filename == "" {
			t.Fatalf("GetLog = %+v", response)
		}
		if i == 0 {
			path += response.Filename
		}
		for _, status := range []string{"Uploading", "Uploaded"} {
			report := receive201(t, record.logs)
			if string(report.Status) != status || report.RequestID != id {
				t.Fatalf("LogStatusNotification = %+v, want %s for %d", report, status, id)
			}
		}
		if file := receive201(t, files); file != (receivedUpload{http.MethodPut, path, logLine}) {
			t.Fatalf("upload = %+v, want %s containing %q", file, path, logLine)
		}
	}
	const redirectID = 92
	response := response201(t, func(reply func(*diagnostics.GetLogResponse, error)) error {
		return server.GetLog("CP-1", reply, "DiagnosticsLog", redirectID, diagnostics.LogParameters{
			RemoteLocation: destination.URL + "/redirect", OldestTimestamp: types.NewDateTime(from), LatestTimestamp: types.NewDateTime(to),
		})
	})
	if response.Status != "Accepted" {
		t.Fatalf("redirect GetLog = %+v", response)
	}
	for _, status := range []string{"Uploading", "UploadFailure"} {
		report := receive201(t, record.logs)
		if string(report.Status) != status || report.RequestID != redirectID {
			t.Fatalf("redirect LogStatusNotification = %+v, want %s", report, status)
		}
	}
	protocols := response201(t, func(reply func(*provisioning.GetVariablesResponse, error)) error {
		return server.GetVariables("CP-1", reply, []provisioning.GetVariableData{{
			Component: types.Component{Name: "OCPPCommCtrlr"}, Variable: types.Variable{Name: "FileTransferProtocols"},
		}})
	})
	if len(protocols.GetVariableResult) != 1 || protocols.GetVariableResult[0].AttributeStatus != "Accepted" ||
		protocols.GetVariableResult[0].AttributeValue != "HTTP,HTTPS,FTP,FTPS,SFTP" {
		t.Fatalf("FileTransferProtocols = %+v", protocols.GetVariableResult)
	}
}

func expectFirmware201(t *testing.T, record *transferCSMS201, id int, statuses ...string) {
	t.Helper()
	for _, status := range statuses {
		report := receive201(t, record.updates)
		if string(report.Status) != status || report.RequestID == nil || *report.RequestID != id {
			t.Fatalf("FirmwareStatusNotification = %+v, want %s for request %d", report, status, id)
		}
	}
}

func TestOCPP201FirmwareUpdate(t *testing.T) {
	// Save must not block: the charger saves on every retry while the CSMS
	// still holds its old connection.
	saved := make(chan struct{})
	var once sync.Once
	server, record, running := startTransfers201(t, charger.Config{Save: func(state charger.State) error {
		if state.Firmware == "fw-2.4.1" {
			once.Do(func() { close(saved) })
		}
		return nil
	}})
	response := response201(t, func(reply func(*firmware.UpdateFirmwareResponse, error)) error {
		return server.UpdateFirmware("CP-1", reply, 0, firmware.Firmware{
			Location: "https://updates.invalid/fw-2.4.1.bin", RetrieveDateTime: types.NewDateTime(time.Now()),
		})
	})
	if response.Status != "Accepted" {
		t.Fatalf("UpdateFirmware = %+v", response)
	}
	expectFirmware201(t, record, 0, "Downloading", "Downloaded", "Installing", "InstallRebooting")
	boot := receive201(t, record.boots)
	if boot.Reason != "FirmwareUpdate" || boot.ChargingStation.FirmwareVersion != "fw-2.4.1" {
		t.Fatalf("firmware boot = %+v", boot)
	}
	expectFirmware201(t, record, 0, "Installed")
	receive201(t, saved)
	if !running.log.has(charger.MessageSent, `"reason":"FirmwareUpdate"`) {
		t.Fatal("the charger did not send its firmware boot")
	}
	state := running.State()
	_, _, restored := startTransfers201(t, charger.Config{Restore: &state})
	if !restored.log.has(charger.MessageSent, `"firmwareVersion":"fw-2.4.1"`) {
		t.Fatal("the charger did not restore the installed firmware version on power-up")
	}
}

func TestOCPP201FirmwareSignatureFailure(t *testing.T) {
	server, record, running := startTransfers201(t, charger.Config{})
	must(t)(running.Fail("signature"))
	update := func(id int, data firmware.Firmware) firmware.UpdateFirmwareStatus {
		return response201(t, func(reply func(*firmware.UpdateFirmwareResponse, error)) error {
			return server.UpdateFirmware("CP-1", reply, id, data)
		}).Status
	}
	data := firmware.Firmware{
		Location: "https://updates.invalid/fw-2.4.1.bin", RetrieveDateTime: types.NewDateTime(time.Now().Add(time.Minute)),
	}
	if status := update(10, data); status != "Accepted" {
		t.Fatalf("scheduled update = %s", status)
	}
	expectFirmware201(t, record, 10, "DownloadScheduled")
	data.RetrieveDateTime = types.NewDateTime(time.Now())
	data.Signature = "c2ltdWxhdGVk"
	if status := update(11, data); status != "Rejected" {
		t.Fatalf("partial signing data = %s", status)
	}
	data.SigningCertificate = "simulated certificate"
	if status := update(12, data); status != "AcceptedCanceled" {
		t.Fatalf("replacement update = %s", status)
	}
	expectFirmware201(t, record, 12, "Downloading", "Downloaded", "InvalidSignature")
	if report := receive201(t, record.securityEvents); report.Type != "InvalidFirmwareSignature" {
		t.Fatalf("security event = %+v", report)
	}
	trigger := response201(t, func(reply func(*remotecontrol.TriggerMessageResponse, error)) error {
		return server.TriggerMessage("CP-1", reply, "FirmwareStatusNotification")
	})
	if trigger.Status != "Accepted" {
		t.Fatalf("TriggerMessage = %+v", trigger)
	}
	expectFirmware201(t, record, 12, "InvalidSignature")
	if version := running.State().Firmware; version != "" {
		t.Fatalf("invalid signature installed firmware %s", version)
	}
	data.InstallDateTime = types.NewDateTime(time.Now().Truncate(time.Second).Add(2 * time.Second))
	if status := update(13, data); status != "Accepted" {
		t.Fatalf("signed update = %s", status)
	}
	expectFirmware201(t, record, 13, "Downloading", "Downloaded", "SignatureVerified", "InstallScheduled", "Installing", "InstallRebooting")
	if boot := receive201(t, record.boots); boot.ChargingStation.FirmwareVersion != "fw-2.4.1" {
		t.Fatalf("firmware boot = %+v", boot)
	}
	expectFirmware201(t, record, 13, "Installed")
	if report := receive201(t, record.securityEvents); report.Type != "FirmwareUpdated" {
		t.Fatalf("security event = %+v", report)
	}
}

func TestOCPP201FirmwareDrainsTransactionAndRecoversAfterDisconnect(t *testing.T) {
	server, record, running := startTransfers201(t, charger.Config{})
	place := model.Place{EVSE: 1, Connector: 1}
	must(t)(running.Charger.Plug(t.Context(), place, ev.Defaults()))
	started := receive201(t, record.events)
	if started.EventType != "Started" || started.TransactionInfo.ChargingState != "Charging" {
		t.Fatalf("TransactionEvent = %+v", started)
	}
	response := response201(t, func(reply func(*firmware.UpdateFirmwareResponse, error)) error {
		return server.UpdateFirmware("CP-1", reply, 23, firmware.Firmware{
			Location: "https://updates.invalid/fw-2.4.1.bin", RetrieveDateTime: types.NewDateTime(time.Now()),
		})
	})
	if response.Status != "Accepted" {
		t.Fatalf("UpdateFirmware = %+v", response)
	}
	expectFirmware201(t, record, 23, "Downloading", "Downloaded")
	reading, err := running.Snapshot().At(1, 1)
	if err != nil || reading.State != "charging" || reading.PowerW == 0 {
		t.Fatalf("firmware download interrupted the transaction: %+v, %v", reading, err)
	}
	must(t)(running.Offline(0))
	must(t)(running.Charger.Unplug(place))
	running.log.waitFor(t, charger.Event, "firmware: rebooting to activate fw-2.4.1")
	if version := running.State().Firmware; version != "fw-2.4.1" {
		t.Fatalf("firmware installed while offline = %s", version)
	}
	must(t)(running.Online())
	if boot := receive201(t, record.boots); boot.Reason != "FirmwareUpdate" || boot.ChargingStation.FirmwareVersion != "fw-2.4.1" {
		t.Fatalf("firmware boot = %+v", boot)
	}
	install := receive201(t, record.updates)
	if install.Status == "Downloaded" && install.RequestID != nil && *install.RequestID == 23 {
		// The disconnect may race the CSMS's acknowledgement of Downloaded.
		install = receive201(t, record.updates)
	}
	if install.Status != "Installing" || install.RequestID == nil || *install.RequestID != 23 {
		t.Fatalf("FirmwareStatusNotification after reconnect = %+v", install)
	}
	expectFirmware201(t, record, 23, "InstallRebooting")
	if ended := receive201(t, record.events); ended.EventType != "Ended" || ended.TransactionInfo.TransactionID != started.TransactionInfo.TransactionID {
		t.Fatalf("TransactionEvent = %+v, want end of %s", ended, started.TransactionInfo.TransactionID)
	}
	expectFirmware201(t, record, 23, "Installed")
}

func TestOCPP201DiagnosticsReplacementAndFailure(t *testing.T) {
	firstStarted := make(chan struct{}, 1)
	firstCanceled := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/first" {
			t.Errorf("unexpected upload to %s", req.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = io.Copy(io.Discard, req.Body)
		firstStarted <- struct{}{}
		select {
		case <-req.Context().Done():
			firstCanceled <- struct{}{}
		case <-releaseFirst:
		}
	}))
	t.Cleanup(destination.Close)
	t.Cleanup(func() { close(releaseFirst) })
	server, record, running := startTransfers201(t, charger.Config{})
	get := func(id int, path string, kind diagnostics.LogType) *diagnostics.GetLogResponse {
		return response201(t, func(reply func(*diagnostics.GetLogResponse, error)) error {
			return server.GetLog("CP-1", reply, kind, id, diagnostics.LogParameters{RemoteLocation: destination.URL + path})
		})
	}
	if result := get(41, "/first", "DiagnosticsLog"); result.Status != "Accepted" {
		t.Fatalf("first GetLog = %+v", result)
	}
	receive201(t, firstStarted)
	if report := receive201(t, record.logs); report.Status != "Uploading" || report.RequestID != 41 {
		t.Fatalf("first LogStatusNotification = %+v", report)
	}
	if result := get(42, "/security", "SecurityLog"); result.Status != "Rejected" || result.Filename != "" {
		t.Fatalf("security GetLog = %+v", result)
	}
	must(t)(running.Fail("upload"))
	if result := get(43, "/replacement", "DiagnosticsLog"); result.Status != "AcceptedCanceled" {
		t.Fatalf("replacement GetLog = %+v", result)
	}
	receive201(t, firstCanceled)
	// The independent receiver predates the Edition 4 cancellation status.
	// Verify that notification on the wire while it checks the other statuses.
	running.log.waitFor(t, charger.MessageSent, `"LogStatusNotification",{"status":"AcceptedCanceled","requestId":41}`)
	for _, status := range []string{"Uploading", "UploadFailure"} {
		if report := receive201(t, record.logs); string(report.Status) != status || report.RequestID != 43 {
			t.Fatalf("replacement LogStatusNotification = %+v, want %s for request 43", report, status)
		}
	}
	trigger := response201(t, func(reply func(*remotecontrol.TriggerMessageResponse, error)) error {
		return server.TriggerMessage("CP-1", reply, "LogStatusNotification")
	})
	if trigger.Status != "Accepted" {
		t.Fatalf("TriggerMessage = %+v", trigger)
	}
	running.log.waitFor(t, charger.MessageSent, `"LogStatusNotification",{"status":"Idle"}`)
}
