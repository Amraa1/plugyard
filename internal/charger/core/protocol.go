package core

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Amraa1/plugyard/internal/ev"
	model "github.com/Amraa1/plugyard/internal/model/definition"
)

const (
	FailDownload  = "download"
	FailInstall   = "install"
	FailUpload    = "upload"
	FailSignature = "signature"
)

var Failures = []string{FailDownload, FailInstall, FailUpload, FailSignature}

// Protocol describes the native constraints a Chargerfile is checked against.
type Protocol struct {
	Version        string
	Reported       string
	VendorLength   int
	ModelLength    int
	FirmwareLength int
	TagLength      int
}

// Runtime is the running charger used by sites and their control interfaces.
// The adapter handles protocol effects of actions on the simulation.
type Runtime interface {
	ID() string
	URL() string
	Run(context.Context) error
	Kill()
	State() State
	Snapshot() Snapshot
	ResolvePlace(evse, connector int, whole bool) (model.Place, ConnectorOCPP, error)
	Plug(context.Context, model.Place, ev.Params) (string, error)
	Unplug(model.Place) (string, error)
	TapTag(context.Context, model.Place, string, string) (string, error)
	StopTransaction(model.Place) (string, error)
	Unlock(model.Place) (string, error)
	Fault(model.Place, Fault) (string, error)
	ClearFault(model.Place) (string, error)
	FaultEVSE(int, Fault) (string, error)
	ClearEVSEFault(int) (string, error)
	Offline(time.Duration) (string, error)
	Online() (string, error)
	Reboot() (string, error)
	Fail(string) (string, error)
}

// ProtocolReadings are native details projected for inspect by the adapter.
type ProtocolReadings struct {
	Authorization map[string]AuthorizationReading
	Profiles      []ProfileReading
	Queued        []QueuedReading
	Transactions  map[int]TransactionReading
}

type AuthorizationReading struct {
	Status      string          `json:"status"`
	ParentIDTag string          `json:"parentIdTag,omitempty"`
	ExpiryDate  json.RawMessage `json:"expiryDate,omitempty"`
}

type ProfileReading struct {
	ConnectorID int
	Place       model.Place
	Profile     json.RawMessage
	ID          int
	Purpose     string
	Kind        string
	Priority    int
	Periods     string
}

type QueuedReading struct {
	Action string
	TxRef  int
}

type TransactionReading struct {
	ID          json.RawMessage
	DisplayID   string
	ParentIDTag string
}
