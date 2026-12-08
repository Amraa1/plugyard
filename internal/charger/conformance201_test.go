package charger_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
	ocpp "github.com/lorenzodonini/ocpp-go/ocpp2.0.1"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/authorization"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/availability"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/data"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/diagnostics"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/meter"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/provisioning"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/remotecontrol"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/transactions"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/types"
)

type independent201 struct {
	boots    chan provisioning.BootNotificationRequest
	statuses chan availability.StatusNotificationRequest
	beats    chan struct{}
	auth     chan authorization.AuthorizeRequest
	events   chan transactions.TransactionEventRequest
	reports  chan provisioning.NotifyReportRequest
	meters   chan meter.MeterValuesRequest
	faults   chan diagnostics.NotifyEventRequest
	diagnostics.CSMSHandler
}

func (rec *independent201) OnMeterValues(_ string, req *meter.MeterValuesRequest) (*meter.MeterValuesResponse, error) {
	rec.meters <- *req
	return &meter.MeterValuesResponse{}, nil
}

func (rec *independent201) OnNotifyEvent(_ string, req *diagnostics.NotifyEventRequest) (*diagnostics.NotifyEventResponse, error) {
	rec.faults <- *req
	return &diagnostics.NotifyEventResponse{}, nil
}

func (rec *independent201) OnAuthorize(_ string, req *authorization.AuthorizeRequest) (*authorization.AuthorizeResponse, error) {
	rec.auth <- *req
	return &authorization.AuthorizeResponse{IdTokenInfo: types.IdTokenInfo{Status: types.AuthorizationStatusAccepted}}, nil
}

func (rec *independent201) OnTransactionEvent(_ string, req *transactions.TransactionEventRequest) (*transactions.TransactionEventResponse, error) {
	rec.events <- *req
	return &transactions.TransactionEventResponse{IDTokenInfo: &types.IdTokenInfo{Status: types.AuthorizationStatusAccepted}}, nil
}

func (rec *independent201) OnBootNotification(_ string, request *provisioning.BootNotificationRequest) (*provisioning.BootNotificationResponse, error) {
	rec.boots <- *request
	return provisioning.NewBootNotificationResponse(types.NewDateTime(time.Now()), 1, provisioning.RegistrationStatusAccepted), nil
}

func (rec *independent201) OnNotifyReport(_ string, req *provisioning.NotifyReportRequest) (*provisioning.NotifyReportResponse, error) {
	rec.reports <- *req
	return &provisioning.NotifyReportResponse{}, nil
}

func (rec *independent201) OnStatusNotification(_ string, request *availability.StatusNotificationRequest) (*availability.StatusNotificationResponse, error) {
	rec.statuses <- *request
	return &availability.StatusNotificationResponse{}, nil
}

func (rec *independent201) OnHeartbeat(string, *availability.HeartbeatRequest) (*availability.HeartbeatResponse, error) {
	select {
	case rec.beats <- struct{}{}:
	default:
	}
	return &availability.HeartbeatResponse{CurrentTime: *types.NewDateTime(time.Now())}, nil
}

func receive201[T any](t *testing.T, reports <-chan T) T {
	t.Helper()
	select {
	case report := <-reports:
		return report
	case <-time.After(5 * time.Second):
		t.Fatal("the CSMS did not receive the expected message")
		var zero T
		return zero
	}
}

func TestOCPP201BootAgainstIndependentCSMS(t *testing.T) {
	m, err := model.Parse([]byte(`vendor: Acme
model: FastOne
firmware: 1.4.2
ocpp: 2.0.1
dataTransfer: [com.acme]
evses:
  - id: 1
    maxPower: 50kW
    connectors: [{type: CCS2}, {type: CHAdeMO}]
  - id: 2
    maxPower: 22kW
    connectors: [{type: Type2}]
ocppConfig:
  - component: VendorCtrlr
    variable: Mode
    evse: 2
    value: eco
`))
	if err != nil {
		t.Fatal(err)
	}
	rec := &independent201{
		boots:    make(chan provisioning.BootNotificationRequest, 8),
		statuses: make(chan availability.StatusNotificationRequest, 32),
		beats:    make(chan struct{}, 1),
		auth:     make(chan authorization.AuthorizeRequest, 8),
		events:   make(chan transactions.TransactionEventRequest, 16),
		reports:  make(chan provisioning.NotifyReportRequest, 16),
		meters:   make(chan meter.MeterValuesRequest, 8),
		faults:   make(chan diagnostics.NotifyEventRequest, 8),
	}
	server := ocpp.NewCSMS(nil, nil)
	server.SetProvisioningHandler(rec)
	server.SetAvailabilityHandler(rec)
	server.SetAuthorizationHandler(rec)
	server.SetTransactionsHandler(rec)
	server.SetMeterHandler(rec)
	server.SetDiagnosticsHandler(rec)
	port := freePort(t)
	go server.Start(port, "/{ws}")
	t.Cleanup(server.Stop)
	running := powerOn(t, charger.Config{ID: "CP-1", Model: m, CSMS: charger.CSMS{URL: fmt.Sprintf("ws://127.0.0.1:%d", port)}})

	boot := receive201(t, rec.boots)
	if boot.Reason != "PowerUp" || boot.ChargingStation.VendorName != "Acme" ||
		boot.ChargingStation.Model != "FastOne" || boot.ChargingStation.FirmwareVersion != "1.4.2" {
		t.Fatalf("BootNotification = %+v", boot)
	}
	for _, place := range []model.Place{{EVSE: 1, Connector: 1}, {EVSE: 1, Connector: 2}, {EVSE: 2, Connector: 1}} {
		status := receive201(t, rec.statuses)
		if status.EvseID != place.EVSE || status.ConnectorID != place.Connector || status.ConnectorStatus != availability.ConnectorStatusAvailable {
			t.Fatalf("StatusNotification = %+v, want Available at %+v", status, place)
		}
	}
	receive201(t, rec.beats)

	modeComponent := types.Component{Name: "VendorCtrlr", EVSE: &types.EVSE{ID: 2}}
	mode := types.Variable{Name: "Mode"}
	get := response201(t, func(reply func(*provisioning.GetVariablesResponse, error)) error {
		return server.GetVariables("CP-1", reply, []provisioning.GetVariableData{{Component: modeComponent, Variable: mode}})
	})
	if item := get.GetVariableResult[0]; item.AttributeStatus != "Accepted" || item.AttributeValue != "eco" {
		t.Fatalf("GetVariables = %+v", item)
	}
	set := response201(t, func(reply func(*provisioning.SetVariablesResponse, error)) error {
		return server.SetVariables("CP-1", reply, []provisioning.SetVariableData{
			{Component: modeComponent, Variable: mode, AttributeValue: "fast"},
			{Component: types.Component{Name: "TxCtrlr"}, Variable: types.Variable{Name: "TxStartPoint"}, AttributeValue: "ParkingBayOccupancy"},
		})
	})
	if set.SetVariableResult[0].AttributeStatus != "Accepted" || set.SetVariableResult[1].AttributeStatus != "Rejected" {
		t.Fatalf("SetVariables = %+v", set)
	}
	report := response201(t, func(reply func(*provisioning.GetBaseReportResponse, error)) error {
		return server.GetBaseReport("CP-1", reply, 12, "FullInventory")
	})
	if report.Status != "Accepted" {
		t.Fatalf("GetBaseReport = %+v", report)
	}
	found := false
	for seq := 0; ; seq++ {
		notify := receive201(t, rec.reports)
		if notify.RequestID != 12 || notify.SeqNo != seq {
			t.Fatalf("NotifyReport = %+v", notify)
		}
		for _, item := range notify.ReportData {
			if item.Component.Name == "VendorCtrlr" && item.Variable.Name == "Mode" {
				found = item.VariableAttribute[0].Value == "fast"
			}
		}
		if !notify.Tbc {
			break
		}
	}
	if !found {
		t.Fatal("device report omits the updated scoped vendor variable")
	}

	place := model.Place{EVSE: 1, Connector: 2}
	if _, err := running.Charger.Plug(t.Context(), place, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	scope := types.EVSE{ID: 1, ConnectorID: &place.Connector}
	occupied := response201(t, func(reply func(*provisioning.GetVariablesResponse, error)) error {
		return server.GetVariables("CP-1", reply, []provisioning.GetVariableData{{
			Component: types.Component{Name: "Connector", EVSE: &scope}, Variable: types.Variable{Name: "AvailabilityState"},
		}})
	})
	if item := occupied.GetVariableResult[0]; item.AttributeStatus != "Accepted" || item.AttributeValue != "Occupied" {
		t.Fatalf("connector availability = %+v", item)
	}
	if _, err := running.Charger.TapTag(t.Context(), place, "EV-42", "ISO15693"); err != nil {
		t.Fatal(err)
	}
	auth := receive201(t, rec.auth)
	if auth.IdToken.IdToken != "EV-42" || auth.IdToken.Type != "ISO15693" {
		t.Fatalf("Authorize = %+v", auth)
	}
	started := receive201(t, rec.events)
	if started.EventType != "Started" || started.SequenceNo != 0 ||
		started.TransactionInfo.TransactionID == "" || started.TransactionInfo.ChargingState != "Charging" ||
		started.Evse == nil || started.Evse.ID != 1 || started.Evse.ConnectorID == nil || *started.Evse.ConnectorID != 2 ||
		len(started.MeterValue) == 0 {
		t.Fatalf("start = %+v", started)
	}
	if _, err := running.Charger.Unplug(place); err != nil {
		t.Fatal(err)
	}
	ended := receive201(t, rec.events)
	if ended.EventType != "Ended" || ended.SequenceNo != 1 ||
		ended.TransactionInfo.TransactionID != started.TransactionInfo.TransactionID ||
		ended.TransactionInfo.StoppedReason != "EVDisconnected" || len(ended.MeterValue) == 0 {
		t.Fatalf("end = %+v", ended)
	}

	place = model.Place{EVSE: 2, Connector: 1}
	if _, err := running.Charger.Plug(t.Context(), place, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	start := response201(t, func(reply func(*remotecontrol.RequestStartTransactionResponse, error)) error {
		return server.RequestStartTransaction("CP-1", reply, 41, types.IdToken{IdToken: "APP", Type: "Central"})
	})
	if start.Status != "Accepted" {
		t.Fatalf("remote start = %+v", start)
	}
	event := receive201(t, rec.events)
	if event.Evse == nil || event.Evse.ID != 2 || event.TransactionInfo.RemoteStartID == nil ||
		*event.TransactionInfo.RemoteStartID != 41 || event.TriggerReason != "RemoteStart" {
		t.Fatalf("remote start event = %+v", event)
	}
	unlock := response201(t, func(reply func(*remotecontrol.UnlockConnectorResponse, error)) error {
		return server.UnlockConnector("CP-1", reply, 2, 1)
	})
	if unlock.Status != "OngoingAuthorizedTransaction" {
		t.Fatalf("unlock while charging = %+v", unlock)
	}
	availabilityChange := response201(t, func(reply func(*availability.ChangeAvailabilityResponse, error)) error {
		return server.ChangeAvailability("CP-1", reply, "Inoperative", func(req *availability.ChangeAvailabilityRequest) {
			req.Evse = &types.EVSE{ID: 2}
		})
	})
	if availabilityChange.Status != "Scheduled" {
		t.Fatalf("disable active EVSE = %+v", availabilityChange)
	}
	stop := response201(t, func(reply func(*remotecontrol.RequestStopTransactionResponse, error)) error {
		return server.RequestStopTransaction("CP-1", reply, event.TransactionInfo.TransactionID)
	})
	if stop.Status != "Accepted" || receive201(t, rec.events).TransactionInfo.StoppedReason != "Remote" {
		t.Fatalf("remote stop = %+v", stop)
	}
	reading, err := running.Snapshot().At(2, 1)
	if err != nil || reading.OCPP.Status != "Unavailable" || !reading.CablePlugged || reading.CableLocked {
		t.Fatalf("scheduled availability after stop = %+v, %v", reading, err)
	}
	trigger := response201(t, func(reply func(*remotecontrol.TriggerMessageResponse, error)) error {
		return server.TriggerMessage("CP-1", reply, "MeterValues", func(req *remotecontrol.TriggerMessageRequest) {
			req.Evse = &types.EVSE{ID: 2}
		})
	})
	if trigger.Status != "Accepted" || receive201(t, rec.meters).EvseID != 2 {
		t.Fatalf("trigger meter = %+v", trigger)
	}
	transfer := response201(t, func(reply func(*data.DataTransferResponse, error)) error {
		return server.DataTransfer("CP-1", reply, "com.acme")
	})
	if transfer.Status != "Accepted" {
		t.Fatalf("DataTransfer = %+v", transfer)
	}
	if _, err := running.Charger.FaultEVSE(1, charger.Fault{Kind: "ground-failure", VendorCode: "G-9"}); err != nil {
		t.Fatal(err)
	}
	fault := receive201(t, rec.faults)
	if len(fault.EventData) != 2 || fault.EventData[0].Component.Name != "EVSE" ||
		fault.EventData[0].Variable.Name != "Problem" || fault.EventData[0].TechCode != "G-9" ||
		fault.EventData[1].Variable.Name != "AvailabilityState" || fault.EventData[1].ActualValue != "Faulted" {
		t.Fatalf("fault notification = %+v", fault)
	}
	reset := response201(t, func(reply func(*provisioning.ResetResponse, error)) error {
		return server.Reset("CP-1", reply, "Immediate")
	})
	if reset.Status != "Accepted" || receive201(t, rec.boots).Reason != "RemoteReset" {
		t.Fatalf("Reset = %+v", reset)
	}
	receive201(t, rec.beats)
	if _, err := running.Charger.ClearEVSEFault(1); err != nil {
		t.Fatal(err)
	}
	requested := response201(t, func(reply func(*remotecontrol.RequestStartTransactionResponse, error)) error {
		return server.RequestStartTransaction("CP-1", reply, 42, types.IdToken{IdToken: "APP", Type: "Central"}, func(req *remotecontrol.RequestStartTransactionRequest) {
			id := 1
			req.EvseID = &id
		})
	})
	place = model.Place{EVSE: 1, Connector: 2}
	if requested.Status != "Accepted" {
		t.Fatalf("remote start before plugging in = %+v", requested)
	}
	if _, err := running.Charger.Plug(t.Context(), place, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	event = receive201(t, rec.events)
	if event.EventType != "Started" || event.TriggerReason != "RemoteStart" || event.Evse == nil ||
		event.Evse.ConnectorID == nil || *event.Evse.ConnectorID != 2 || event.TransactionInfo.RemoteStartID == nil ||
		*event.TransactionInfo.RemoteStartID != 42 {
		t.Fatalf("remote-start-first event = %+v", event)
	}
	if _, err := running.Charger.Unplug(place); err != nil {
		t.Fatal(err)
	}
	receive201(t, rec.events)
	points := response201(t, func(reply func(*provisioning.SetVariablesResponse, error)) error {
		return server.SetVariables("CP-1", reply, []provisioning.SetVariableData{{
			Component: types.Component{Name: "TxCtrlr"}, Variable: types.Variable{Name: "TxStartPoint"}, AttributeValue: "EVConnected",
		}})
	})
	if points.SetVariableResult[0].AttributeStatus != "Accepted" {
		t.Fatalf("set EVConnected = %+v", points)
	}
	if _, err := running.Charger.Plug(t.Context(), place, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	event = receive201(t, rec.events)
	if event.EventType != "Started" || event.IDToken != nil || event.TransactionInfo.ChargingState != "EVConnected" {
		t.Fatalf("transaction before authorization = %+v", event)
	}
	if _, err := running.Charger.Unplug(place); err != nil {
		t.Fatal(err)
	}
	if stopped := receive201(t, rec.events); stopped.EventType != "Ended" || stopped.TransactionInfo.TransactionID != event.TransactionInfo.TransactionID {
		t.Fatalf("unplug before authorization = %+v", stopped)
	}
}

func response201[T any](t *testing.T, call func(func(*T, error)) error) *T {
	t.Helper()
	type result struct {
		body *T
		err  error
	}
	replies := make(chan result, 1)
	if err := call(func(body *T, err error) { replies <- result{body, err} }); err != nil {
		t.Fatal(err)
	}
	reply := receive201(t, replies)
	if reply.err != nil {
		t.Fatal(reply.err)
	}
	return reply.body
}

func TestOCPP201PowerLossReplaysOfflineTransaction(t *testing.T) {
	m, err := model.Parse([]byte(`vendor: Acme
model: Wallbox
firmware: 1
ocpp: 2.0.1
startOn: plug
connectors: [{id: 1, type: Type2, maxPower: 22kW}]
`))
	if err != nil {
		t.Fatal(err)
	}
	rec := &independent201{
		boots:    make(chan provisioning.BootNotificationRequest, 4),
		statuses: make(chan availability.StatusNotificationRequest, 8),
		beats:    make(chan struct{}, 1), events: make(chan transactions.TransactionEventRequest, 8),
	}
	server := ocpp.NewCSMS(nil, nil)
	server.SetProvisioningHandler(rec)
	server.SetAvailabilityHandler(rec)
	server.SetTransactionsHandler(rec)
	port := freePort(t)
	go server.Start(port, "/{ws}")
	t.Cleanup(server.Stop)

	var mu sync.Mutex
	var saved charger.State
	cfg := charger.Config{
		ID: "CP-2", Model: m,
		CSMS:     charger.CSMS{URL: fmt.Sprintf("ws://127.0.0.1:%d", port)},
		Declared: &charger.Declared{Connection: charger.Offline},
		Save: func(state charger.State) error {
			mu.Lock()
			saved = state
			mu.Unlock()
			return nil
		},
	}
	first := powerOn(t, cfg)
	first.log.waitFor(t, charger.Event, "powered on")
	place := model.Place{EVSE: 1, Connector: 1}
	if _, err := first.Charger.Plug(t.Context(), place, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	reading, err := first.Snapshot().At(1, 1)
	if err != nil || !reading.TransactionRunning || !reading.TagAccepted || reading.State != "charging" {
		t.Fatalf("offline start = %+v, %v", reading, err)
	}
	first.Kill()
	first.stop()
	mu.Lock()
	checkpoint := saved
	mu.Unlock()
	cfg.Declared, cfg.Restore = nil, &checkpoint
	second := powerOn(t, cfg)
	start, end := receive201(t, rec.events), receive201(t, rec.events)
	if start.EventType != "Started" || start.SequenceNo != 0 || !start.Offline ||
		start.IDToken == nil || start.IDToken.Type != "NoAuthorization" || start.IDToken.IdToken != "" {
		t.Fatalf("offline start event = %+v", start)
	}
	if end.EventType != "Ended" || end.SequenceNo != 1 || !end.Offline ||
		end.TransactionInfo.TransactionID != start.TransactionInfo.TransactionID || end.TransactionInfo.StoppedReason != "PowerLoss" ||
		end.MeterValue[0].SampledValue[0].Value != checkpoint.Connectors[0].MeterWh {
		t.Fatalf("power loss end event = %+v", end)
	}
	reading, err = second.Snapshot().At(1, 1)
	if err != nil || !reading.CablePlugged || reading.TransactionRunning || reading.TagAccepted || reading.PowerW != 0 {
		t.Fatalf("restored EV = %+v, %v", reading, err)
	}
}
