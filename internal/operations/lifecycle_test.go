package operations_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/operations"
)

func TestPowerKeepsSiteIdentityAfterLostReply(t *testing.T) {
	dir := socketDir(t)
	var requests atomic.Int32
	for _, site := range []string{"a", "b", "c"} {
		serve(t, dir, site, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/info":
				json.NewEncoder(w).Encode(control.Info{Site: site, Protocol: control.ProtocolVersion})
			case "/v1/chargers":
				fmt.Fprintf(w, `[{"site":%q,"chargePointId":"CP","powered":true}]`, site)
			case "/v1/power":
				requests.Add(1)
				var req control.PowerRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Op != "restart" || len(req.ChargePointIDs) != 1 || req.ChargePointIDs[0] != "CP" {
					t.Errorf("power request: %+v, %v", req, err)
				}
				if site == "b" {
					panic(http.ErrAbortHandler)
				}
				json.NewEncoder(w).Encode([]control.ExecResult{{ChargePointID: "CP", OK: site == "a"}})
			default:
				t.Errorf("unexpected %s", r.URL.Path)
			}
		})
	}
	ctx := t.Context()
	session, err := operations.Open(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	_, _, err = session.Power(ctx, operations.Selection{Patterns: []string{"CP"}}, "restart", false)
	var issue *operations.Error
	if !errors.As(err, &issue) || issue.Kind != operations.Ambiguous || requests.Load() != 0 {
		t.Fatalf("ambiguous request: %v", err)
	}
	a := operations.ChargerRef{Site: "a", ChargePointID: "CP"}
	refs := []operations.ChargerRef{a, a, {Site: "b", ChargePointID: "CP"}, {Site: "c", ChargePointID: "CP"}}
	got, _, err := session.Power(ctx, operations.Selection{Refs: refs}, "restart", false)
	if err != nil || len(got) != 3 || requests.Load() != 3 {
		t.Fatalf("requests=%d results=%+v err=%v", requests.Load(), got, err)
	}
	for i, want := range []operations.Outcome{operations.Succeeded, operations.Unknown, operations.Rejected} {
		if got[i].Charger != refs[i+1] || got[i].Outcome != want {
			t.Errorf("result %d: %+v", i, got[i])
		}
	}
	if !errors.As(got[1].Err, &issue) || issue.Kind != operations.Unavailable {
		t.Errorf("lost reply: %v", got[1].Err)
	}
}
