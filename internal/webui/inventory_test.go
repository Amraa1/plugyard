package webui

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/store"
)

func TestInventoryBoundary(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(datadir.Env, dir)
	db, err := store.Open(dir, "north")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.Apply(store.Change{Put: []store.Charger{{ID: "CP-1", Name: "visitor", Spec: store.Spec{CSMSURL: "wss://private:private@csms.example.org:443/private?private#private"}}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer("127.0.0.1:7080", Management())
	defer srv.Close()
	_, key := readLaunch(t, srv)
	token := srv.exchange(key)
	for _, test := range []struct {
		path, method, auth string
		status             int
	}{
		{"_ui/inventory", "GET", "", 401}, {"_ui/inventory", "GET", token, 200}, {"_ui/inventory", "POST", token, 405}, {"v1/inventory", "GET", token, 404}, {"mcp", "GET", token, 404},
	} {
		r := httptest.NewRequest(test.method, srv.URL()+test.path, nil)
		r.Header.Set("Origin", strings.TrimSuffix(srv.URL(), "/"))
		if test.auth != "" {
			r.Header.Set("Authorization", "Bearer "+test.auth)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != test.status || strings.Contains(body, "private") || strings.Contains(body, "CP-1") != (test.status == 200) {
			t.Errorf("%s %s got %d, expected %d, or unsafe response", test.method, test.path, w.Code, test.status)
		}
		if test.status == 200 && !strings.Contains(body, "wss://csms.example.org:443") {
			t.Error("missing sanitized endpoint")
		}
	}
}
