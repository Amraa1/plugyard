package core

// Fault is something wrong with a connector, or with the charger as a whole.
type Fault struct {
	Kind string `json:"kind,omitempty"`
	// Code accepts the native spelling in older files and action bodies.
	Code          string `json:"code,omitempty"`
	StopsCharging *bool  `json:"stopsCharging,omitempty"`
	// Info is free text about the fault.
	Info string `json:"info,omitempty"`
	// VendorCode is the vendor's own code for the fault.
	VendorCode string `json:"vendorCode,omitempty"`
}

var faultKinds = map[string]bool{
	"ground-failure":         false,
	"over-current":           false,
	"over-voltage":           false,
	"under-voltage":          false,
	"high-temperature":       false,
	"connector-lock-failure": false,
	"ev-communication-error": false,
	"power-switch-failure":   false,
	"power-meter-failure":    false,
	"internal-error":         false,
	"reader-failure":         true,
	"weak-signal":            true,
	"local-list-conflict":    true,
	"reset-failure":          true,
	"other":                  false,
}

func FaultKinds() string {
	return "ground-failure, over-current, over-voltage, under-voltage, high-temperature, connector-lock-failure, ev-communication-error, power-switch-failure, power-meter-failure, internal-error, reader-failure, weak-signal, local-list-conflict, reset-failure, other"
}

func ValidFaultKind(kind string) bool {
	_, ok := faultKinds[kind]
	return ok
}

func (f *Fault) Stops() bool {
	if f == nil {
		return false
	}
	if f.StopsCharging != nil {
		return *f.StopsCharging
	}
	return !faultKinds[f.Kind]
}
