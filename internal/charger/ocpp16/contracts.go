package ocpp16

import "github.com/Amraa1/plugyard/internal/charger/core"

type (
	Config            = core.Config
	ConfigKey         = core.ConfigKey
	ConnectorSnapshot = core.ConnectorSnapshot
	ConnectorOCPP     = core.ConnectorOCPP
	ChargerOCPP       = core.ChargerOCPP
	ConnectorState    = core.ConnectorState
	Declared          = core.Declared
	Fault             = core.Fault
	Snapshot          = core.Snapshot
	State             = core.State
	TxState           = core.TxState
	Entry             = core.Entry
)

const (
	Connecting      = core.Connecting
	Online          = core.Online
	Offline         = core.Offline
	Stopped         = core.Stopped
	Event           = core.Event
	MessageReceived = core.MessageReceived
	MessageSent     = core.MessageSent
)
