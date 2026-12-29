package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/names"
	"github.com/Amraa1/plugyard/internal/store"
)

// ErrNameTaken marks a charger name that another charger on the machine has.
var ErrNameTaken = errors.New("already used")

// Desired is a charger as the files declare it.
type Desired struct {
	ID string
	// Name is the name the user gave, or empty.
	Name string
	Spec store.Spec
}

// StateLoss identifies a charger affected by destructive reconciliation.
type StateLoss struct {
	ID     string
	Reason string
}

// plan is what bringing saved state in line with the files takes.
type plan struct {
	change store.Change
	// confirm lists, per charge point ID, why saved state would be lost.
	confirm []StateLoss
}

// reconcile compares the chargers the files declare with the ones saved for
// the site. others is the saved state of every site, used to keep names
// unique on the machine.
func reconcile(siteName string, want []Desired, have []store.Charger, others []store.Site) (plan, error) {
	var p plan
	saved := map[string]store.Charger{}
	for _, c := range have {
		saved[c.ID] = c
	}
	wanted := map[string]bool{}
	for _, d := range want {
		wanted[d.ID] = true
	}

	// taken maps each name in use to where it is used.
	taken := map[string]string{}
	for _, s := range others {
		if s.Meta.Name == siteName {
			continue
		}
		for _, c := range s.Chargers {
			taken[c.Name] = fmt.Sprintf("charger %s of site %s", c.ID, s.Meta.Name)
		}
	}
	for _, c := range have {
		if !wanted[c.ID] {
			if c.State != nil {
				p.confirm = append(p.confirm, StateLoss{c.ID, "is no longer declared; its saved state will be deleted"})
			}
			p.change.Remove = append(p.change.Remove, c.ID)
			continue
		}
		taken[c.Name] = "charger " + c.ID
	}

	// Names the user gave come first, so that a made-up name never takes
	// one of them.
	for _, d := range want {
		if d.Name == "" {
			continue
		}
		old, exists := saved[d.ID]
		if exists && old.Name == d.Name {
			continue
		}
		if where, used := taken[d.Name]; used {
			return p, fmt.Errorf("the name %q is %w by %s", d.Name, ErrNameTaken, where)
		}
		if exists {
			delete(taken, old.Name)
		}
		taken[d.Name] = "charger " + d.ID
	}

	for _, d := range want {
		old, exists := saved[d.ID]
		name := d.Name
		switch {
		case name != "":
		case exists:
			name = old.Name
		default:
			name = names.Generate(func(n string) bool { _, used := taken[n]; return used })
			taken[name] = "charger " + d.ID
		}

		if exists && old.State != nil {
			before, after := len(old.Spec.Model.Connectors), len(d.Spec.Model.Connectors)
			if before != after {
				p.confirm = append(p.confirm, StateLoss{d.ID, fmt.Sprintf("went from %s to %s; its saved state will be reset", countConnectors(before), countConnectors(after))})
				p.change.Reset = append(p.change.Reset, d.ID)
			}
		}
		p.change.Put = append(p.change.Put, store.Charger{ID: d.ID, Name: name, Power: !d.Spec.Declared.Stopped(), Spec: d.Spec})
	}
	return p, nil
}

func countConnectors(n int) string {
	if n == 1 {
		return "1 connector"
	}
	return fmt.Sprintf("%d connectors", n)
}

// Definition contains the resolved, non-secret settings for a site.
type Definition struct {
	Meta     store.Meta
	Chargers []Desired
}

type PrepareOptions struct {
	NoStart bool
	Memory  bool
	Confirm func(losses []StateLoss) error
}

// Prepared describes the saved site and its open store.
type Prepared struct {
	Store    *store.Store
	Chargers []store.Charger
	Site     string
	Existing bool
	Restored bool
}

// Prepare saves a definition without launching a process. The caller owns
// the returned store and may serve it in the foreground or close it.
func Prepare(ctx context.Context, dir string, def Definition, opts PrepareOptions) (*Prepared, error) {
	if opts.Memory && opts.NoStart {
		return nil, &Error{Kind: InvalidRequest, Err: fmt.Errorf("stopped creation requires persistent storage")}
	}
	if !opts.Memory {
		unlock, err := store.LockDefinitions(ctx, dir)
		if err != nil {
			return nil, &Error{Kind: Unavailable, Err: err}
		}
		defer unlock()
	}
	meta, want := def.Meta, def.Chargers
	client, err := probeSite(ctx, dir, meta.Name)
	if err != nil {
		return nil, err
	}
	if client != nil {
		client.Close()
		return nil, &Error{Kind: Conflict, Err: fmt.Errorf("site %q: %w", meta.Name, control.ErrAlreadyRunning)}
	}
	others, err := store.All(dir)
	if err != nil {
		return nil, err
	}

	// Check name collisions before creating a database for a new site.
	var have []store.Charger
	var old store.Meta
	for _, saved := range others {
		if saved.Meta.Name == meta.Name {
			old, have = saved.Meta, saved.Chargers
			break
		}
	}
	result := &Prepared{Site: meta.Name}
	if opts.NoStart && hasDefinition(old, have) {
		if !sameDefinition(def, old, have) {
			return nil, definitionConflict(meta.Name)
		}
		result.Existing = true
		result.Restored = old.Down
	}
	if err := checkOwner(meta, old, have); err != nil {
		return nil, err
	}

	p, err := reconcile(meta.Name, want, have, others)
	if err != nil {
		return nil, &Error{Kind: InvalidRequest, Err: err}
	}
	var st *store.Store
	if opts.Memory {
		if store.Exists(dir, meta.Name) {
			return nil, fmt.Errorf("charger %s has saved state, which --rm would not use; remove it with \"plugyard rm %s\" or leave --rm out", meta.Name, meta.Name)
		}
		st, err = store.OpenMemory(meta.Name)
	} else if result.Existing {
		st, err = store.OpenExisting(dir, meta.Name)
	} else {
		st, err = store.Open(dir, meta.Name)
	}
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Prepared, error) {
		st.Close()
		return nil, err
	}

	result.Store = st
	result.Chargers = p.change.Put
	if opts.NoStart {
		for i := range p.change.Put {
			p.change.Put[i].Power = false
		}
		if result.Existing && !result.Restored {
			return result, nil
		}
		if result.Restored {
			// Restore visibility only. Keep every saved charger byte-for-byte.
			p.change = store.Change{}
		}
		p.change.Check = func(current store.Site) error {
			if result.Restored {
				if current.Meta.Down && sameDefinition(def, current.Meta, current.Chargers) {
					return nil
				}
			} else if !hasDefinition(current.Meta, current.Chargers) {
				return nil
			}
			return definitionConflict(meta.Name)
		}
	} else if len(p.confirm) > 0 {
		if opts.Confirm == nil {
			return fail(&Error{Kind: Conflict, Err: fmt.Errorf("site %q requires confirmation before losing saved state", meta.Name)})
		}
		if err := opts.Confirm(p.confirm); err != nil {
			return fail(err)
		}
	}
	p.change.Meta = &meta
	if err := st.Apply(p.change); err != nil {
		return fail(err)
	}

	return result, nil
}

// checkOwner keeps a standalone charger and a site with a file from taking
// each other's name.
func checkOwner(meta, old store.Meta, have []store.Charger) error {
	if len(have) == 0 || old.Implicit == meta.Implicit {
		return nil
	}
	if old.Implicit {
		return &Error{Kind: Conflict, Err: fmt.Errorf("the name %q is taken by a charger started with \"plugyard run\"; remove it with \"plugyard rm %s\" or give the site another name", meta.Name, meta.Name)}
	}
	return &Error{Kind: Conflict, Err: fmt.Errorf("a site named %q already exists; use another charge point ID, or wipe the site with \"plugyard site down --reset -s %s\"", meta.Name, meta.Name)}
}

func definitionConflict(name string) error {
	return &Error{Kind: Conflict, Err: fmt.Errorf("site %q has a different saved definition; --no-start cannot change it", name)}
}

// A newly opened database has only a site name until its first Apply.
func hasDefinition(meta store.Meta, chargers []store.Charger) bool {
	return len(chargers) > 0 || meta.Down || meta.File != "" || meta.Implicit
}

// Compare only the persisted definition. Runtime state, the last power
// selection and generated names omitted on a retry are not inputs.
func sameDefinition(def Definition, old store.Meta, have []store.Charger) bool {
	old.Down = false
	if len(have) != len(def.Chargers) || !sameSettings(old, def.Meta) {
		return false
	}
	byID := make(map[string]store.Charger, len(have))
	for _, c := range have {
		byID[c.ID] = c
	}
	for _, d := range def.Chargers {
		c, ok := byID[d.ID]
		if !ok || (d.Name != "" && c.Name != d.Name) || !sameSettings(c.Spec, d.Spec) {
			return false
		}
	}
	return true
}

// Compare in the store's JSON representation so omitted defaults and
// transient fields compare as they will after reopening.
func sameSettings[T store.Meta | store.Spec](a, b T) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}
