package operations

import (
	"context"
	"errors"
	"fmt"

	"github.com/Amraa1/plugyard/internal/store"
)

// AttachFile records the site file of a saved site that has none. The file
// must declare exactly what is saved, so nothing about the site changes and it
// may be running.
func AttachFile(ctx context.Context, dir string, def Definition) error {
	unlock, err := store.LockDefinitions(ctx, dir)
	if err != nil {
		return &Error{Kind: Unavailable, Err: err}
	}
	defer unlock()
	if !store.Exists(dir, def.Meta.Name) {
		return &Error{Kind: NotFound, Err: fmt.Errorf("no site is named %q", def.Meta.Name)}
	}
	st, err := store.OpenExisting(dir, def.Meta.Name)
	if err != nil {
		return err
	}
	saved, err := st.Load()
	if err != nil {
		return errors.Join(err, st.Close())
	}
	file := def.Meta.File
	def.Meta.File = ""
	if saved.Meta.File != "" || saved.Meta.Implicit || !sameDefinition(def, saved.Meta, saved.Chargers) {
		st.Close()
		return &Error{Kind: Conflict, Err: fmt.Errorf("site %q has a file already, or its files would not say the same as its saved settings", def.Meta.Name)}
	}
	saved.Meta.File = file
	return errors.Join(st.SetMeta(saved.Meta), st.Close())
}
