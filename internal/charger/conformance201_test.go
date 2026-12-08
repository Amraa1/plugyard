package charger_test

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
	wire "github.com/lorenzodonini/ocpp-go/ocpp"
	ocpp "github.com/lorenzodonini/ocpp-go/ocpp2.0.1"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/authorization"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/availability"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/data"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/diagnostics"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/meter"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/provisioning"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/remotecontrol"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/smartcharging"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/transactions"
	"github.com/lorenzodonini/ocpp-go/ocpp2.0.1/types"
	independentJSON "github.com/lorenzodonini/ocpp-go/ocppj"
	independentWS "github.com/lorenzodonini/ocpp-go/ws"
)

type smartChargingHandler = smartcharging.CSMSHandler

type independent201 struct {
	boots    chan provisioning.BootNotificationRequest
	statuses chan availability.StatusNotificationRequest
	beats    chan struct{}
	auth     chan authorization.AuthorizeRequest
	events   chan transactions.TransactionEventRequest
	reports  chan provisioning.NotifyReportRequest
	meters   chan meter.MeterValuesRequest
	faults   chan diagnostics.NotifyEventRequest
	profiles chan smartcharging.ReportChargingProfilesRequest
	diagnostics.CSMSHandler
	smartChargingHandler
}

func (rec *independent201) OnReportChargingProfiles(_ string, req *smartcharging.ReportChargingProfilesRequest) (*smartcharging.ReportChargingProfilesResponse, error) {
	rec.profiles <- *req
	return &smartcharging.ReportChargingProfilesResponse{}, nil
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

// ocpp-go v0.19.0 models the composite confirmation using an older layout.
// Register the published 2.0.1 layout while keeping its CSMS and wire encoding.
type composite201Feature struct {
	smartcharging.GetCompositeScheduleFeature
}

func (composite201Feature) GetResponseType() reflect.Type {
	return reflect.TypeFor[composite201Response]()
}

type composite201Response struct {
	Status   string `json:"status"`
	Schedule *struct {
		EVSE     int                            `json:"evseId"`
		Duration int                            `json:"duration"`
		Start    time.Time                      `json:"scheduleStart"`
		Unit     string                         `json:"chargingRateUnit"`
		Periods  []types.ChargingSchedulePeriod `json:"chargingSchedulePeriod"`
	} `json:"schedule"`
}

func (*composite201Response) GetFeatureName() string { return "GetCompositeSchedule" }

func TestOCPP201SmartCharging(t *testing.T) {
	m, err := model.Parse([]byte(`vendor: Acme
model: SmartOne
firmware: 1.0
ocpp: 2.0.1
startOn: plug
evses:
  - id: 1
    maxPower: 22kW
    connectors: [{type: Type2}, {type: Type2}]
  - id: 2
    maxPower: 22kW
    connectors: [{type: Type2}]
`))
	if err != nil {
		t.Fatal(err)
	}
	rec := &independent201{
		boots:    make(chan provisioning.BootNotificationRequest, 4),
		statuses: make(chan availability.StatusNotificationRequest, 32),
		profiles: make(chan smartcharging.ReportChargingProfilesRequest, 8),
		events:   make(chan transactions.TransactionEventRequest, 16),
	}
	ws := independentWS.NewServer()
	endpoint := independentJSON.NewServer(ws, nil, nil,
		wire.NewProfile("PublishedCompositeSchedule", composite201Feature{}), smartcharging.Profile,
		provisioning.Profile, availability.Profile, transactions.Profile, remotecontrol.Profile)
	server := ocpp.NewCSMS(endpoint, ws)
	server.SetProvisioningHandler(rec)
	server.SetAvailabilityHandler(rec)
	server.SetSmartChargingHandler(rec)
	server.SetTransactionsHandler(rec)
	port := freePort(t)
	go server.Start(port, "/{ws}")
	t.Cleanup(server.Stop)
	running := powerOn(t, charger.Config{ID: "SMART", Model: m, CSMS: charger.CSMS{URL: fmt.Sprintf("ws://127.0.0.1:%d", port)}})
	receive201(t, rec.boots)
	for range 3 {
		receive201(t, rec.statuses)
	}

	set := func(evseID int, profile *types.ChargingProfile) {
		t.Helper()
		response := response201(t, func(reply func(*smartcharging.SetChargingProfileResponse, error)) error {
			return server.SetChargingProfile("SMART", reply, evseID, profile)
		})
		if response.Status != "Accepted" {
			t.Fatalf("SetChargingProfile = %+v", response)
		}
	}
	profile := func(id, stack int, purpose types.ChargingProfilePurposeType, watts float64) *types.ChargingProfile {
		schedule := types.NewChargingSchedule(id, types.ChargingRateUnitWatts, types.NewChargingSchedulePeriod(0, watts))
		schedule.StartSchedule = types.NewDateTime(time.Now().Add(-time.Minute))
		return types.NewChargingProfile(id, stack, purpose, types.ChargingProfileKindAbsolute, []types.ChargingSchedule{*schedule})
	}
	set(0, profile(10, 0, types.ChargingProfilePurposeChargingStationMaxProfile, 30000))
	set(1, profile(11, 2, types.ChargingProfilePurposeTxDefaultProfile, 10000))
	place := model.Place{EVSE: 1, Connector: 2}
	if _, err := running.Charger.Plug(t.Context(), place, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	started := receive201(t, rec.events)
	reading, err := running.Snapshot().At(1, 2)
	if err != nil || started.EventType != "Started" || reading.PowerW != 10000 {
		t.Fatalf("transaction = %+v, outlet = %+v, error = %v", started, reading, err)
	}
	composite := func(evseID, duration int, unit types.ChargingRateUnitType) *composite201Response {
		t.Helper()
		return response201(t, func(reply func(*composite201Response, error)) error {
			return server.SendRequestAsync("SMART", &smartcharging.GetCompositeScheduleRequest{EvseID: evseID, Duration: duration, ChargingRateUnit: unit}, func(response wire.Response, err error) {
				schedule, _ := response.(*composite201Response)
				reply(schedule, err)
			})
		})
	}
	forecast := composite(0, 3600, "")
	if forecast.Status != "Accepted" || forecast.Schedule == nil || forecast.Schedule.EVSE != 0 || forecast.Schedule.Duration != 3600 ||
		forecast.Schedule.Start.IsZero() || forecast.Schedule.Unit != "W" || len(forecast.Schedule.Periods) != 1 || forecast.Schedule.Periods[0].Limit != 25000 {
		t.Fatalf("composite schedule = %+v, schedule = %+v", forecast, forecast.Schedule)
	}
	if response := composite(0, 7*24*3600+1, "W"); response.Status != "Rejected" {
		t.Fatalf("overlong composite schedule = %+v", response)
	}
	get := func(evse *int, requestID int) *smartcharging.GetChargingProfilesResponse {
		t.Helper()
		return response201(t, func(reply func(*smartcharging.GetChargingProfilesResponse, error)) error {
			return server.GetChargingProfiles("SMART", reply, smartcharging.ChargingProfileCriterion{
				ChargingLimitSource: []types.ChargingLimitSourceType{types.ChargingLimitSourceCSO},
			}, func(req *smartcharging.GetChargingProfilesRequest) { req.EvseID, req.RequestID = evse, requestID })
		})
	}
	if result := get(nil, 18); result.Status != "Accepted" {
		t.Fatalf("GetChargingProfiles = %+v", result)
	}
	first, last := receive201(t, rec.profiles), receive201(t, rec.profiles)
	if first.RequestID != 18 || first.EvseID != 0 || !first.Tbc || first.ChargingLimitSource != "CSO" || first.ChargingProfile[0].ID != 10 ||
		last.RequestID != 18 || last.EvseID != 1 || last.Tbc || last.ChargingProfile[0].ID != 11 {
		t.Fatalf("ReportChargingProfiles = %+v and %+v", first, last)
	}
	clear := response201(t, func(reply func(*smartcharging.ClearChargingProfileResponse, error)) error {
		return server.ClearChargingProfile("SMART", reply, func(req *smartcharging.ClearChargingProfileRequest) {
			req.ChargingProfileID = new(11)
		})
	})
	if clear.Status != "Accepted" || get(new(1), 19).Status != "NoProfiles" {
		t.Fatalf("clear = %+v, want accepted and no remaining EVSE profiles", clear)
	}
	updated := receive201(t, rec.events)
	reading, err = running.Snapshot().At(1, 2)
	if err != nil || updated.TriggerReason != "ChargingRateChanged" || updated.TransactionInfo.TransactionID != started.TransactionInfo.TransactionID || reading.PowerW != 22000 {
		t.Fatalf("transaction = %+v, outlet = %+v, error = %v", updated, reading, err)
	}

	schedule := types.NewChargingSchedule(12, types.ChargingRateUnitAmperes,
		types.NewChargingSchedulePeriod(0, 0), types.ChargingSchedulePeriod{StartPeriod: 1, Limit: 16, NumberPhases: new(1)})
	remoteProfile := types.NewChargingProfile(12, 0, types.ChargingProfilePurposeTxProfile, types.ChargingProfileKindRelative, []types.ChargingSchedule{*schedule})
	remote := response201(t, func(reply func(*remotecontrol.RequestStartTransactionResponse, error)) error {
		return server.RequestStartTransaction("SMART", reply, 42, types.IdToken{IdToken: "remote", Type: types.IdTokenTypeCentral},
			func(req *remotecontrol.RequestStartTransactionRequest) {
				req.EvseID, req.ChargingProfile = new(2), remoteProfile
			})
	})
	if remote.Status != "Accepted" {
		t.Fatalf("RequestStartTransaction = %+v", remote)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		waiting, err := running.Snapshot().At(2, 1)
		if err == nil && waiting.TagAccepted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("accepted remote start did not authorize the EVSE")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := running.Charger.Plug(t.Context(), model.Place{EVSE: 2, Connector: 1}, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	var suspended, resumed transactions.TransactionEventRequest
	for resumed.EventType == "" {
		event := receive201(t, rec.events)
		switch {
		case event.TransactionInfo.RemoteStartID != nil && *event.TransactionInfo.RemoteStartID == 42:
			suspended = event
		case suspended.EventType != "" && event.TransactionInfo.TransactionID == suspended.TransactionInfo.TransactionID:
			resumed = event
		}
	}
	if suspended.EventType != "Started" || suspended.TransactionInfo.ChargingState != "SuspendedEVSE" ||
		resumed.EventType != "Updated" || resumed.TriggerReason != "ChargingStateChanged" || resumed.TransactionInfo.ChargingState != "Charging" {
		t.Fatalf("remote transaction suspended with %+v and resumed with %+v", suspended, resumed)
	}
	reading, err = running.Snapshot().At(2, 1)
	if err != nil || reading.PowerW != 3680 {
		t.Fatalf("outlet = %+v, error = %v", reading, err)
	}
	peer, err := running.Snapshot().At(1, 2)
	if err != nil || peer.PowerW != 15000 {
		t.Fatalf("other EVSE = %+v, error = %v, want its 15 kW share", peer, err)
	}
	forecast = composite(2, 60, "A")
	if forecast.Status != "Accepted" || forecast.Schedule == nil || len(forecast.Schedule.Periods) != 1 {
		t.Fatalf("EVSE 2 current forecast = %+v", forecast)
	}
	forecastPeriod := forecast.Schedule.Periods[0]
	if forecastPeriod.Limit != 16 || forecastPeriod.NumberPhases == nil || *forecastPeriod.NumberPhases != 1 {
		t.Fatalf("EVSE 2 current forecast = %+v", forecastPeriod)
	}
	stationCurrent := profile(10, 0, types.ChargingProfilePurposeChargingStationMaxProfile, 32)
	stationCurrent.ChargingSchedule[0].ChargingRateUnit = types.ChargingRateUnitAmperes
	stationCurrent.ChargingSchedule[0].ChargingSchedulePeriod[0].NumberPhases = new(1)
	set(0, stationCurrent)
	transactionCurrent := profile(12, 0, types.ChargingProfilePurposeTxProfile, 8)
	transactionCurrent.TransactionID = suspended.TransactionInfo.TransactionID
	transactionCurrent.ChargingSchedule[0].ChargingRateUnit = types.ChargingRateUnitAmperes
	set(2, transactionCurrent)
	reading, err = running.Snapshot().At(2, 1)
	if err != nil || reading.PowerW != 1840 {
		t.Fatalf("shared one-phase outlet = %+v, error = %v, want 8 A at 230 V", reading, err)
	}
	forecast = composite(2, 60, "A")
	if forecast.Schedule == nil || len(forecast.Schedule.Periods) != 1 || forecast.Schedule.Periods[0].Limit != 8 {
		t.Fatalf("shared one-phase forecast = %+v", forecast)
	}
	set(0, profile(10, 0, types.ChargingProfilePurposeChargingStationMaxProfile, 30000))

	checkpoint := running.State()
	running.Kill()
	running.stop()
	restored := powerOn(t, charger.Config{
		ID: "SMART", Model: m, Restore: &checkpoint,
		CSMS: charger.CSMS{URL: fmt.Sprintf("ws://127.0.0.1:%d", port)},
	})
	receive201(t, rec.boots)
	if result := get(nil, 20); result.Status != "Accepted" {
		t.Fatalf("GetChargingProfiles after power loss = %+v", result)
	}
	recovered := receive201(t, rec.profiles)
	if recovered.RequestID != 20 || recovered.Tbc || len(recovered.ChargingProfile) != 1 || recovered.ChargingProfile[0].ID != 10 {
		t.Fatalf("profiles after power loss = %+v, want only the station maximum", recovered)
	}
	controller := types.Component{Name: "SmartChargingCtrlr"}
	entries := types.Variable{Name: "Entries", Instance: "ChargingProfiles"}
	threshold := types.Variable{Name: "LimitChangeSignificance"}
	configured := response201(t, func(reply func(*provisioning.SetVariablesResponse, error)) error {
		return server.SetVariables("SMART", reply, []provisioning.SetVariableData{
			{Component: controller, Variable: threshold, AttributeValue: "12.5"},
			{Component: controller, Variable: threshold, AttributeValue: "NaN"},
		})
	})
	if configured.SetVariableResult[0].AttributeStatus != "Accepted" || configured.SetVariableResult[1].AttributeStatus != "Rejected" {
		t.Fatalf("SetVariables = %+v", configured)
	}
	settings := response201(t, func(reply func(*provisioning.GetVariablesResponse, error)) error {
		return server.GetVariables("SMART", reply, []provisioning.GetVariableData{
			{Component: controller, Variable: entries}, {Component: controller, Variable: threshold},
		})
	})
	if settings.GetVariableResult[0].AttributeValue != "1" || settings.GetVariableResult[1].AttributeValue != "12.5" {
		t.Fatalf("GetVariables = %+v", settings)
	}
	reading, err = restored.Snapshot().At(2, 1)
	if err != nil || reading.TransactionRunning || !reading.CablePlugged {
		t.Fatalf("restored outlet = %+v, error = %v", reading, err)
	}
	boundary := response201(t, func(reply func(*provisioning.SetVariablesResponse, error)) error {
		component := types.Component{Name: "TxCtrlr"}
		return server.SetVariables("SMART", reply, []provisioning.SetVariableData{
			{Component: component, Variable: types.Variable{Name: "TxStartPoint"}, AttributeValue: "EnergyTransfer"},
			{Component: component, Variable: types.Variable{Name: "TxStopPoint"}, AttributeValue: "EnergyTransfer"},
		})
	})
	for _, setting := range boundary.SetVariableResult {
		if setting.AttributeStatus != "Accepted" {
			t.Fatalf("SetVariables = %+v", boundary)
		}
	}
	set(2, types.NewChargingProfile(13, 1, types.ChargingProfilePurposeTxDefaultProfile, types.ChargingProfileKindRelative,
		[]types.ChargingSchedule{*types.NewChargingSchedule(13, types.ChargingRateUnitWatts,
			types.NewChargingSchedulePeriod(0, 0), types.NewChargingSchedulePeriod(1, 4000), types.NewChargingSchedulePeriod(2, 0))}))
	secondPlace := model.Place{EVSE: 2, Connector: 1}
	if _, err := restored.Charger.Unplug(secondPlace); err != nil {
		t.Fatal(err)
	}
	if _, err := restored.Charger.Plug(t.Context(), secondPlace, ev.Defaults()); err != nil {
		t.Fatal(err)
	}
	waiting, err := restored.Snapshot().At(2, 1)
	if err != nil || waiting.TransactionRunning || waiting.PowerW != 0 {
		t.Fatalf("outlet during the first zero period = %+v, error = %v", waiting, err)
	}
	var energyTxID string
	for {
		event := receive201(t, rec.events)
		if event.EventType == "Started" && event.Evse != nil && event.Evse.ID == 2 && !event.Offline {
			energyTxID = event.TransactionInfo.TransactionID
			if event.TransactionInfo.ChargingState != "Charging" {
				t.Fatalf("energy transfer start = %+v", event)
			}
		}
		if energyTxID != "" && event.EventType == "Ended" && event.TransactionInfo.TransactionID == energyTxID {
			break
		}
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
