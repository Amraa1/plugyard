package operations

import (
	"fmt"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/names"
	"github.com/Amraa1/plugyard/internal/site"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/internal/store"
)

// CheckSiteFile makes sure every charger a site file declares can be
// created, and returns the distinct CSMS URLs they connect to.
func CheckSiteFile(sf *sitefile.Site) ([]string, error) {
	var members []site.Member
	for _, entry := range sf.Entries {
		for _, spec := range entry.Chargers {
			m := site.Member{ID: spec.ID, Model: spec.Model, CSMS: spec.CSMS, Declared: spec.Declared}
			if _, err := charger.New(charger.Config{ID: m.ID, Model: m.Model, CSMS: m.CSMS, Declared: m.Declared}); err != nil {
				return nil, &Error{Kind: InvalidRequest, Err: fmt.Errorf("chargers.%s: %w", entry.Name, err)}
			}
			members = append(members, m)
		}
	}
	s, err := site.New(site.Config{Name: sf.Name}, members)
	if err != nil {
		return nil, &Error{Kind: InvalidRequest, Err: err}
	}
	return s.CSMS(), nil
}

// SiteDefinition resolves the settings to persist from a checked site file.
func SiteDefinition(sf *sitefile.Site) Definition {
	meta := store.Meta{
		Name:        sf.Name,
		File:        sf.Path,
		Speed:       sf.Speed,
		ConnectRate: sf.ConnectRate,
		EVs:         sf.EVs,
		LogMaxSize:  sf.LogMaxSize,
		LogFiles:    sf.LogFiles,

		AllowUploads:              sf.AllowUploads,
		UploadsInsecureSkipVerify: sf.UploadsInsecureSkipVerify,
	}
	return Definition{Meta: meta, Chargers: desiredFromFile(sf)}
}

// desiredFromFile lists the chargers a site file declares, in the form
// saved state is compared with.
func desiredFromFile(sf *sitefile.Site) []Desired {
	var want []Desired
	for _, c := range sf.Chargers() {
		want = append(want, Desired{
			ID:   c.ID,
			Name: c.Name,
			Spec: store.Spec{
				Model:              c.Model,
				CSMSURL:            c.CSMS.URL,
				InsecureSkipVerify: c.CSMS.InsecureSkipVerify,
				HasPassword:        c.CSMS.Password != "",
				EV:                 c.EV,
				Declared:           c.Declared,
			},
		})
	}
	return want
}

// ChargerDefinition validates a standalone charger and discards its password.
func ChargerDefinition(config charger.Config, name string, allowUploads []string, uploadsInsecure bool) (Definition, error) {
	id := config.ID
	if _, err := charger.New(config); err != nil {
		return Definition{}, &Error{Kind: InvalidRequest, Err: err}
	}
	if name != "" {
		if err := names.Validate(name); err != nil {
			return Definition{}, &Error{Kind: InvalidRequest, Err: fmt.Errorf("--name: %w", err)}
		}
	}

	for _, host := range allowUploads {
		if err := sitefile.CheckUploadHost(host); err != nil {
			return Definition{}, &Error{Kind: InvalidRequest, Err: fmt.Errorf("--allow-upload: %w", err)}
		}
	}
	meta := store.Meta{Name: id, Implicit: true, Speed: config.Speed, AllowUploads: allowUploads, UploadsInsecureSkipVerify: uploadsInsecure}
	want := []Desired{{
		ID:   id,
		Name: name,
		Spec: store.Spec{
			Model:              config.Model,
			CSMSURL:            config.CSMS.URL,
			InsecureSkipVerify: config.CSMS.InsecureSkipVerify,
			HasPassword:        config.CSMS.Password != "",
		},
	}}
	return Definition{Meta: meta, Chargers: want}, nil
}

// StartCount is how many chargers a normal site start would power on.
func (d Definition) StartCount() int {
	n := 0
	for _, c := range d.Chargers {
		if !c.Spec.Declared.Stopped() {
			n++
		}
	}
	return n
}
