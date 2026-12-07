// Package control is the channel between plugyard commands and the process
// that owns a running site: HTTP with JSON over a Unix domain socket in the
// data directory (see docs/adr/0004). The channel is internal and may change
// between versions.
package control

import (
	"errors"
	"fmt"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
)

// ProtocolVersion changes whenever requests or answers change shape. A
// command only talks to a site that speaks the same version.
const ProtocolVersion = 10

const (
	socketPrefix = "s-"
	socketSuffix = ".sock"
)

// SocketPath returns the socket file of the site with the given name.
func SocketPath(dataDir, siteName string) string {
	return datadir.SiteBase(dataDir, siteName) + socketSuffix
}

// Info identifies the process behind a socket.
type Info struct {
	Protocol int    `json:"protocol"`
	Site     string `json:"site"`
	PID      int    `json:"pid"`
	// Chargers is the number of chargers in the site, powered on or not.
	Chargers int `json:"chargers"`
	// Powered is the number of chargers that are powered on.
	Powered int `json:"powered"`
	// CSMS lists the distinct CSMS URLs the site connects to.
	CSMS []string `json:"csms"`
	// Speed is how many times faster than real time EVs charge.
	Speed float64 `json:"speed"`
}

// ChargerState is a charger's state together with the site it runs in.
type ChargerState struct {
	Site string `json:"site"`
	// Name is the charger's name, unique on the machine.
	Name string `json:"name"`
	// Powered is carried on the control socket. Public readings use the
	// charger state, including "stopped" when powered off.
	Powered bool `json:"-"`
	charger.Snapshot
}

// wireState is ChargerState as it travels over the socket, where Powered
// must not be left out.
type wireState struct {
	ChargerState
	Powered bool `json:"powered"`
}

// Power operations that PowerRequest can carry.
const (
	OpStart   = "start"
	OpStop    = "stop"
	OpRestart = "restart"
	OpKill    = "kill"
	OpRemove  = "rm"
)

// PowerRequest asks a site to power some of its chargers on or off, or to
// remove them.
type PowerRequest struct {
	ChargePointIDs []string `json:"chargePointIds"`
	Op             string   `json:"op"`
	// Force lets OpRemove stop a running charger first.
	Force bool `json:"force,omitempty"`
}

// Actions that ExecRequest can carry.
const (
	ActionPlug    = "plug"
	ActionUnplug  = "unplug"
	ActionTap     = "tap"
	ActionStop    = "stop"
	ActionUnlock  = "unlock"
	ActionFault   = "fault"
	ActionClear   = "clear"
	ActionOffline = "offline"
	ActionOnline  = "online"
	ActionReboot  = "reboot"
	ActionFail    = "fail"
)

// WholeCharger reports whether an action is about a charger as a whole and
// not one of its connectors.
func WholeCharger(action string) bool {
	return action == ActionOffline || action == ActionOnline || action == ActionReboot || action == ActionFail
}

// ChargerByDefault reports whether an omitted address selects the whole charger.
func ChargerByDefault(action string) bool {
	return WholeCharger(action) || action == ActionFault || action == ActionClear
}

// CheckAddress validates an address before it is resolved against a charger.
func CheckAddress(action string, evse, connector *int) error {
	switch {
	case WholeCharger(action) && (evse != nil || connector != nil):
		return fmt.Errorf("%s acts on the whole charger and takes no address", action)
	case evse != nil && *evse < 1:
		return errors.New("the EVSE number must be 1 or more")
	case connector != nil && (*connector < 0 || (*connector == 0 && (evse != nil || !ChargerByDefault(action)))):
		return errors.New("the connector number must be 1 or more")
	}
	return nil
}

// ExecRequest asks a site to run one action on some of its chargers.
type ExecRequest struct {
	ChargePointIDs []string `json:"chargePointIds"`
	Action         string   `json:"action"`
	// Connector is local to EVSE when supplied, or a native OCPP number otherwise.
	Connector int `json:"connector,omitempty"`
	EVSE      int `json:"evse,omitempty"`
	// Fault is the fault a fault action reports.
	Fault charger.Fault `json:"fault"`
	// For is how long an offline action lasts; zero means until online.
	For time.Duration `json:"for,omitempty"`
	// Fail is what a fail action makes fail: one of charger.Failures.
	Fail string `json:"fail,omitempty"`
	// Tag is the tag presented by a tap.
	Tag     string `json:"tag,omitempty"`
	TagType string `json:"type,omitempty"`
	// EVPreset names an EV preset of the site to plug in.
	EVPreset string `json:"evPreset,omitempty"`
	// EV holds the EV parameters given with a plug. They take precedence
	// over the preset.
	EV ev.Overrides `json:"ev"`
}

// ExecResult says what an action did on one charger.
type ExecResult struct {
	ChargePointID string `json:"chargePointId"`
	model.Place
	OCPP charger.ConnectorOCPP `json:"ocpp,omitzero"`
	OK   bool                  `json:"ok"`
	// Message is the outcome when OK, and the reason when not.
	Message string `json:"message"`
}

// Inspection is everything a site knows about one of its chargers.
type Inspection struct {
	Model   *model.Model `json:"model"`
	CSMSURL string       `json:"csmsUrl"`
	// State is nil for a charger that has never run.
	State *charger.State `json:"state"`
	// Declared is the charger's declared state, or nil when its site file
	// declares none.
	Declared *charger.Declared `json:"declared,omitempty"`
}
