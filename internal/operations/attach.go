package operations

import (
	"context"
	"errors"
	"fmt"

	"github.com/Amraa1/plugyard/internal/store"
)

// AttachFile records the site file of a saved site whose file was from, or
// empty for none. The file must declare exactly what is saved, so nothing
// about the site changes and it may be running.
func AttachFile(ctx context.Context, dir string, def Definition, from string) error {
	return setFile(ctx, dir, def.Meta.Name, from, def.Meta.File, func(saved store.Site) error {
		def.Meta.File = from
		if !sameDefinition(def, saved.Meta, saved.Chargers) {
			return &Error{Kind: Conflict, Err: fmt.Errorf("the files of site %q would not say the same as its saved settings", def.Meta.Name)}
		}
		return nil
	})
}

// RelinkFile records another site file for a saved site whose file was from.
// It changes no setting, also when the file has others.
func RelinkFile(ctx context.Context, dir, name, from, file string) error {
	return setFile(ctx, dir, name, from, file, func(store.Site) error { return nil })
}

func setFile(ctx context.Context, dir, name, from, file string, check func(store.Site) error) error {
	unlock, err := store.LockDefinitions(ctx, dir)
	if err != nil {
		return &Error{Kind: Unavailable, Err: err}
	}
	defer unlock()
	if !store.Exists(dir, name) {
		return &Error{Kind: NotFound, Err: fmt.Errorf("no site is named %q", name)}
	}
	st, err := store.OpenExisting(dir, name)
	if err != nil {
		return err
	}
	saved, err := st.Load()
	if err != nil {
		return errors.Join(err, st.Close())
	}
	if saved.Meta.File != from || saved.Meta.Implicit {
		st.Close()
		return &Error{Kind: Conflict, Err: fmt.Errorf("site %q has another file by now, or cannot have one", name)}
	}
	if err := check(saved); err != nil {
		st.Close()
		return err
	}
	saved.Meta.File = file
	return errors.Join(st.SetMeta(saved.Meta), st.Close())
}
