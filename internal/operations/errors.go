package operations

import "fmt"

// Kind allows adapters to map failures without parsing terminal text.
type Kind string

const (
	Conflict        Kind = "conflict"
	NotFound        Kind = "not_found"
	Stopped         Kind = "stopped"
	Ambiguous       Kind = "ambiguous"
	VersionConflict Kind = "version_conflict"
	InvalidRequest  Kind = "invalid_request"
	Unavailable     Kind = "unavailable"
)

type Error struct {
	Kind Kind
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func NoMatch(arg string) error {
	return &Error{Kind: NotFound, Err: fmt.Errorf("no charger matches %q", arg)}
}
