package core

import (
	"context"
	"time"

	model "github.com/Amraa1/plugyard/internal/model/definition"
)

// CSMS says how to reach the CSMS.
type CSMS struct {
	// URL is the CSMS endpoint, ws:// or wss://. The charge point ID is
	// appended to its path.
	URL string
	// Password, if set, is sent with HTTP Basic authentication, with the
	// charge point ID as the user name.
	Password string
	// InsecureSkipVerify disables TLS certificate verification.
	InsecureSkipVerify bool
}

// Timing holds the charger's own timeouts. Zero values select the defaults.
type Timing struct {
	// CallTimeout is how long to wait for the CSMS to answer a message.
	CallTimeout time.Duration
	// ReconnectMin and ReconnectMax bound the wait between connection
	// attempts, which doubles after each failure.
	ReconnectMin time.Duration
	ReconnectMax time.Duration
	// Tick is how often the EVs on the connectors are advanced.
	Tick time.Duration
	// Reboot is how long the charger is away when it reboots.
	Reboot time.Duration
	// Download and Install are how long a firmware download and a firmware
	// installation take at speed 1.
	Download time.Duration
	Install  time.Duration
	// UploadTimeout is how long one attempt to upload diagnostics may take.
	UploadTimeout time.Duration
}

// Config describes one charger.
type Config struct {
	// ID is the charge point ID.
	ID    string
	Model *model.Model
	CSMS  CSMS
	// Speed multiplies the rate of EV charging and energy accumulation.
	// Zero means 1. Protocol timers are not affected.
	Speed  float64
	Timing Timing
	// BeforeDial, if set, is called before every connection attempt and
	// may wait. A site uses it to pace the connections of its chargers.
	BeforeDial func(ctx context.Context) error
	// Log, if set, receives the charger's events and OCPP messages. It is
	// called from several goroutines and must not block.
	Log func(Entry)
	// Restore, if set, is the state saved when the charger last had power.
	Restore *State
	// Declared, if set, is the state the charger's site file says it is in
	// each time it powers on. Where it speaks, it takes the place of
	// Restore.
	Declared *Declared
	// Diagnostics, if set, returns the charger's log between two moments, as
	// the file GetDiagnostics asks for. A zero time leaves that end open.
	Diagnostics func(from, to time.Time) ([]byte, error)
	// AllowUploads lists the hosts diagnostics may be uploaded to besides
	// the machine the CSMS is on.
	AllowUploads []string
	// UploadsInsecureSkipVerify turns off the check of the certificate of
	// an https or ftps server diagnostics are uploaded to.
	UploadsInsecureSkipVerify bool
	// Save, if set, is given the charger's state whenever something worth
	// keeping has changed: at once for transactions and queued messages, and
	// every MeterSaveInterval seconds for meter readings.
	Save func(State) error
}

// EntryKind tells the kinds of log entry apart.
type EntryKind int

const (
	// Event is something that happened to the charger, in words.
	Event EntryKind = iota
	// MessageSent is a raw OCPP message sent to the CSMS.
	MessageSent
	// MessageReceived is a raw OCPP message received from the CSMS.
	MessageReceived
)

// Entry is one line of a charger's log.
type Entry struct {
	Time          time.Time
	ChargePointID string
	Kind          EntryKind
	Text          string
}

// Connection states, as shown by "plugyard ps".
const (
	Connecting = "connecting"
	Online     = "online"
	Offline    = "offline"
)

// ConfigKey is one configuration key of a charger.
type ConfigKey struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Readonly bool   `json:"readonly"`
}
