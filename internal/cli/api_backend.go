package cli

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/api"
	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/operations"
)

// apiBackend does for the API what the commands do for a terminal, with
// the same code, so that a call and the command of the same name cannot
// drift apart.
type apiBackend struct{}

// apiError turns what a command would print into what the API answers.
func apiError(err error) error {
	var match *operations.Error
	if errors.As(err, &match) {
		switch match.Kind {
		case operations.Stopped:
			return api.Errorf(http.StatusConflict, "%s", match.Error())
		case operations.Ambiguous:
			// The command line names the site with -s; a call does it
			// in its address.
			text := strings.Replace(match.Error(), "choose one with -s", "choose one with ?site=<name>", 1)
			return api.Errorf(http.StatusConflict, "%s", text)
		case operations.InvalidRequest:
			return api.Errorf(http.StatusBadRequest, "%s", match.Error())
		case operations.NotFound:
			return api.Errorf(http.StatusNotFound, "%s", match.Error())
		}
	}
	// What would be a mistake in a command is one in a call.
	var usage *UsageError
	if errors.As(err, &usage) {
		return api.Errorf(http.StatusBadRequest, "%s", usage.Error())
	}
	return err
}

func (apiBackend) Chargers(ctx context.Context, site string) ([]control.ChargerState, error) {
	w, err := operations.Open(ctx, site)
	if err != nil {
		return nil, apiError(err)
	}
	defer w.Close()
	var chargers []control.ChargerState
	for _, t := range w.Targets {
		chargers = append(chargers, t.State)
	}
	return chargers, nil
}

func (apiBackend) Inspect(ctx context.Context, site, name string) (any, error) {
	if operations.IsPattern(name) {
		return nil, api.Errorf(http.StatusBadRequest, "this shows one charger, so %q cannot be a pattern", name)
	}
	view, err := inspectOne(ctx, site, name)
	if err != nil {
		return nil, apiError(err)
	}
	return view, nil
}

// apiOptions says which options an action of the API takes.
var apiOptions = map[string][]string{
	control.ActionPlug:    {"evse", "connector", "ev", "battery", "soc", "maxPower", "targetSoc", "curve"},
	control.ActionUnplug:  {"evse", "connector"},
	control.ActionTap:     {"evse", "connector", "tag", "type"},
	control.ActionFault:   {"evse", "connector", "kind", "code", "info", "vendorCode", "stopsCharging"},
	control.ActionClear:   {"evse", "connector"},
	control.ActionStop:    {"evse", "connector"},
	control.ActionUnlock:  {"evse", "connector"},
	control.ActionOffline: {"for"},
	control.ActionOnline:  {},
	control.ActionReboot:  {},
	control.ActionFail:    {"step"},
}

// execRequest checks the options of an action and turns them into what a
// site is asked to do.
func execRequest(a api.Action) (control.ExecRequest, error) {
	req := control.ExecRequest{Action: a.Name}
	bad := func(format string, args ...any) (control.ExecRequest, error) {
		return req, api.Errorf(http.StatusBadRequest, format, args...)
	}

	given := map[string]bool{
		"evse": a.EVSE != nil, "connector": a.Connector != nil, "tag": a.Tag != "", "type": a.Type != "", "kind": a.Kind != "", "stopsCharging": a.StopsCharging != nil, "code": a.Code != "", "info": a.Info != "",
		"vendorCode": a.VendorCode != "", "for": a.For != "", "step": a.Step != "", "ev": a.EV != "",
		"battery": a.Battery != "", "soc": a.SoC != "", "maxPower": a.MaxPower != "", "targetSoc": a.TargetSoC != "", "curve": a.Curve != "",
	}
	takes := apiOptions[a.Name]
	for option, set := range given {
		if set && !slices.Contains(takes, option) {
			if len(takes) == 0 {
				return bad("%s takes no options, and %q was given", a.Name, option)
			}
			return bad("%s does not take %q: it takes %s", a.Name, option, strings.Join(takes, ", "))
		}
	}

	if err := control.CheckAddress(a.Name, a.EVSE, a.Connector); err != nil {
		return bad("%v", err)
	}
	if a.EVSE != nil {
		req.EVSE = *a.EVSE
	}
	if a.Connector != nil {
		req.Connector = *a.Connector
	}

	switch a.Name {
	case control.ActionPlug:
		var params ev.Overrides
		option := func(name, value string, parse func(string) (float64, error), into **float64) error {
			if value == "" {
				return nil
			}
			v, err := parse(value)
			if err != nil {
				return api.Errorf(http.StatusBadRequest, "%s: %v", name, err)
			}
			*into = &v
			return nil
		}
		power := func(s string) (float64, error) {
			p, err := model.ParsePower(s)
			return float64(p), err
		}
		for _, err := range []error{
			option("battery", a.Battery, ev.ParseEnergy, &params.BatteryWh),
			option("soc", a.SoC, ev.ParsePercent, &params.SoC),
			option("maxPower", a.MaxPower, power, &params.MaxPowerW),
			option("targetSoc", a.TargetSoC, ev.ParsePercent, &params.TargetSoC),
		} {
			if err != nil {
				return req, err
			}
		}
		if a.Curve != "" {
			curve, err := ev.BuiltinCurve(a.Curve)
			if err != nil {
				return bad("curve: %v", err)
			}
			params.Curve = &curve
		}
		req.EV, req.EVPreset = params, a.EV
	case control.ActionTap:
		if a.Tag == "" {
			return bad("tap needs \"tag\", the tag identifier")
		}
		req.Tag = a.Tag
		tagType, err := model.TagType(a.Type)
		if err != nil {
			return bad("%v", err)
		}
		req.TagType = tagType
	case control.ActionFault:
		fault, err := charger.NormalizeFault(charger.Fault{Kind: a.Kind, Code: a.Code, StopsCharging: a.StopsCharging, Info: a.Info, VendorCode: a.VendorCode})
		if err != nil {
			return bad("%v", err)
		}
		req.Fault = fault
	case control.ActionOffline:
		if a.For != "" {
			d, err := time.ParseDuration(a.For)
			if err != nil || d <= 0 {
				return bad("for must be a time above zero, such as 30s")
			}
			req.For = d
		}
	case control.ActionFail:
		if !slices.Contains(charger.Failures, a.Step) {
			return bad("fail needs \"step\", one of %s", strings.Join(charger.Failures, ", "))
		}
		req.Fail = a.Step
	}
	return req, nil
}

func (apiBackend) Exec(ctx context.Context, site, pattern string, action api.Action) ([]control.ExecResult, error) {
	if err := operations.CheckPattern(pattern); err != nil {
		return nil, api.Errorf(http.StatusBadRequest, "%v", err)
	}
	req, err := execRequest(action)
	if err != nil {
		return nil, err
	}
	w, err := operations.Open(ctx, site)
	if err != nil {
		return nil, apiError(err)
	}
	defer w.Close()
	results, err := execOn(ctx, w, pattern, req)
	if err != nil {
		return nil, apiError(err)
	}
	return results, nil
}

func (apiBackend) Wait(ctx context.Context, site, pattern string, wait api.Wait) ([]api.Waited, error) {
	if err := operations.CheckPattern(pattern); err != nil {
		return nil, api.Errorf(http.StatusBadRequest, "%v", err)
	}
	state, connection, err := waitState(wait.State)
	if err != nil {
		return nil, apiError(err)
	}
	if connection && (wait.Connector != nil || wait.EVSE != nil) {
		return nil, api.Errorf(http.StatusBadRequest, "%s is a state of the whole charger, so it takes no address", state)
	}
	q := waiting{site: site, patterns: []string{pattern}, state: state, connection: connection, timeout: wait.Timeout}
	if wait.EVSE != nil {
		q.evse = *wait.EVSE
	}
	if wait.Connector != nil {
		q.connector = *wait.Connector
	}
	chargers, err := q.run(ctx)
	if err != nil {
		return nil, apiError(err)
	}
	return chargers, nil
}

func (apiBackend) Logs(ctx context.Context, site, pattern string, query api.LogQuery) ([]api.LogLine, error) {
	if err := operations.CheckPattern(pattern); err != nil {
		return nil, api.Errorf(http.StatusBadRequest, "%v", err)
	}
	since, err := parseSince(query.Since)
	switch {
	case errors.Is(err, errSinceNegative):
		return nil, api.Errorf(http.StatusBadRequest, "since cannot be negative")
	case err != nil:
		return nil, api.Errorf(http.StatusBadRequest, "invalid since %v", err)
	}
	dir, sites, err := logSites(ctx, site, pattern)
	if err != nil {
		return nil, apiError(err)
	}
	// A charger that has not run yet has no log, which is no lines.
	_, entries, _ := readLogs(dir, sites, query.Events, since, query.Tail)
	lines := make([]api.LogLine, 0, len(entries))
	for _, e := range entries {
		lines = append(lines, logLine(e))
	}
	return lines, nil
}
