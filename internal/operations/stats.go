package operations

import "github.com/Amraa1/plugyard/internal/control"

// Stats is what a charger delivers and has exchanged. Stats of several
// chargers add up.
type Stats struct {
	// PowerW is the power delivered now, over all connectors.
	PowerW float64 `json:"powerW"`
	// EnergyWh is the sum of the meter registers.
	EnergyWh float64 `json:"energyWh"`
	// Transactions is the number of connectors with a transaction.
	Transactions int `json:"transactions"`
	// MessagesSent and MessagesReceived count OCPP messages since the
	// charger was powered on.
	MessagesSent     int64 `json:"messagesSent"`
	MessagesReceived int64 `json:"messagesReceived"`
}

func (s *Stats) Add(other Stats) {
	s.PowerW += other.PowerW
	s.EnergyWh += other.EnergyWh
	s.Transactions += other.Transactions
	s.MessagesSent += other.MessagesSent
	s.MessagesReceived += other.MessagesReceived
}

// ReadStats adds up the connectors of a running charger.
func ReadStats(c control.ChargerState) Stats {
	s := Stats{MessagesSent: c.MessagesSent, MessagesReceived: c.MessagesReceived}
	for _, k := range c.Connectors {
		s.PowerW += k.PowerW
		s.EnergyWh += k.MeterWh
		if k.TransactionRunning {
			s.Transactions++
		}
	}
	return s
}
