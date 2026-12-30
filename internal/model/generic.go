package model

import (
	"fmt"
	"slices"

	"github.com/Amraa1/plugyard/internal/model/definition"
)

// Generic is a ready-made model for creating a charger without a Chargerfile.
type Generic struct {
	ID    string
	Model *Model
	// Chargerfile is the text of a Chargerfile that declares the model.
	Chargerfile string
}

var generics = buildGenerics()

// Generics returns the ready-made models, by OCPP version and power.
func Generics() []Generic { return slices.Clone(generics) }

func buildGenerics() []Generic {
	var all []Generic
	for _, version := range []string{OCPP16, definition.OCPP201} {
		for _, kind := range []struct{ id, name, connector, power, supply string }{
			{"ac-7.4", "AC 7.4 kW", "Type2", "7.4kW", "phases: 1"},
			{"ac-22", "AC 22 kW", "Type2", "22kW", "phases: 3"},
			// Limits given in amps apply to the DC side.
			{"dc-50", "DC 50 kW", "CCS2", "50kW", "phases: 1\nvoltage: 400"},
			{"dc-150", "DC 150 kW", "CCS2", "150kW", "phases: 1\nvoltage: 400"},
			{"dc-350", "DC 350 kW", "CCS2", "350kW", "phases: 1\nvoltage: 800"},
		} {
			text := fmt.Sprintf("vendor: Generic\nmodel: %s\nfirmware: 1.0.0\nocpp: %s\n%s\nevses:\n  - id: 1\n    maxPower: %s\n    connectors: [{ type: %s }]\n",
				kind.name, version, kind.supply, kind.power, kind.connector)
			m, err := Parse([]byte(text))
			if err != nil {
				panic(err)
			}
			all = append(all, Generic{ID: kind.id + "-" + version, Model: m, Chargerfile: text})
		}
	}
	return all
}
