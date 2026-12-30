package webui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (b tab) models() map[string]modelView {
	b.t.Helper()
	res := b.do(http.MethodGet, "/_ui/models", "")
	var list []modelView
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil || res.StatusCode != http.StatusOK {
		b.t.Fatalf("%d %v", res.StatusCode, err)
	}
	all := map[string]modelView{}
	for _, m := range list {
		all[m.ID] = m
	}
	return all
}

const customModel = `{"vendor":"Acme","model":"Duo 60","firmware":"2.1","protocol":"2.0.1","phases":"1","voltage":"400",
	"evses":[{"power":"60kW","connectors":"CCS2, CHAdeMO"},{"power":"22 kW","connectors":"Type2"}]}`

func TestACustomModelIsReusedAcrossSitesAndChargers(t *testing.T) {
	b, _ := lifecycleTab(t)
	made := b.send("/_ui/models", customModel, http.StatusOK)
	if made["id"] != "file:acme-duo-60.yaml" || made["protocol"] != "2.0.1" {
		t.Fatalf("%v", made)
	}
	site := func(name, model string) string {
		return `{"name":"` + name + `","csmsUrl":"ws://localhost:1","groups":[{"model":"` + model + `","list":true,"ids":"` + name + `-1"}]}`
	}
	b.send("/_ui/sites", site("West", "file:acme-duo-60.yaml"), http.StatusOK)
	b.send("/_ui/sites", site("East", "file:acme-duo-60.yaml"), http.StatusOK)
	b.send("/_ui/sites", site("Far", "dc-50-1.6"), http.StatusOK)
	b.send("/_ui/chargers", `{"id":"SOLO","csmsUrl":"ws://localhost:1","model":"file:acme-duo-60.yaml"}`, http.StatusOK)
	b.send("/_ui/sites", site("Out", "file:../site.yaml"), http.StatusUnprocessableEntity)

	models := b.models()
	if used := models["file:acme-duo-60.yaml"].UsedBy; strings.Join(used, " ") != "East West" {
		t.Errorf("the custom model is used by %v", used)
	}
	// The file of a ready-made model is not a second model.
	if ready := models["dc-50-1.6"]; strings.Join(ready.UsedBy, " ") != "Far" || ready.Path == "" || len(models) != 11 {
		t.Errorf("the ready-made model is %+v, of %d", ready, len(models))
	}
}

func TestModelMistakesAreShownAtTheirFields(t *testing.T) {
	b, _ := lifecycleTab(t)
	got := b.send("/_ui/models", `{"evses":[{}]}`, http.StatusUnprocessableEntity)
	expect(t, got["errors"], `{"vendor":"required","model":"required","firmware":"required","protocol":"required","phases":"phases","voltage":"voltage","evses.0.power":"required","evses.0.connectors":"required"}`)

	bad := strings.NewReplacer("Acme", strings.Repeat("A", 60), "22 kW", "22", `"phases":"1"`, `"phases":"4"`).Replace(customModel)
	errors := b.send("/_ui/models", bad, http.StatusUnprocessableEntity)["errors"].(map[string]any)
	if len(errors) != 3 || errors["vendor"] == nil || errors["phases"] == nil || errors["evses.1.power"] == nil {
		t.Errorf("%v", errors)
	}
}

func TestModelsAreDuplicatedImportedAndExported(t *testing.T) {
	b, _ := lifecycleTab(t)
	dir := t.TempDir()
	text := "# my charger\n" + chargerfile + "settings: { heartbeatInterval: 5m }\n"
	path := put(t, filepath.Join(dir, "Chargerfile"), text)

	b.send("/_ui/models/import", `{"path":"Chargerfile"}`, http.StatusBadRequest)
	b.send("/_ui/models/import", `{"path":`+quote(put(t, filepath.Join(dir, "x.yaml"), "a: 1\n"))+`}`, http.StatusBadRequest)
	imported := b.send("/_ui/models/import", `{"path":`+quote(path)+`}`, http.StatusOK)
	id := imported["id"].(string)
	if again := b.send("/_ui/models/import", `{"path":`+quote(path)+`}`, http.StatusOK); again["id"] != id {
		t.Errorf("importing it again made %v", again["id"])
	}

	expect(t, b.send("/_ui/models/duplicate", `{"id":"`+id+`","name":"Duo"}`, http.StatusUnprocessableEntity)["errors"], `{"name":"sameName"}`)
	copied := b.send("/_ui/models/duplicate", `{"id":"`+id+`","name":"Trio"}`, http.StatusOK)
	got := string(must(os.ReadFile(copied["path"].(string))))
	if want := strings.Replace(text, "model: Duo", `model: "Trio"`, 1); got != want {
		t.Errorf("the duplicate is:\n%s", got)
	}

	for _, id := range []string{copied["id"].(string), "ac-22-1.6"} {
		body := `{"id":"` + id + `","folder":` + quote(dir) + `}`
		out := b.send("/_ui/models/export", body, http.StatusOK)
		if filepath.Dir(out["path"].(string)) != dir {
			t.Errorf("exported to %v", out)
		}
		if again := b.send("/_ui/models/export", body, http.StatusConflict); again["kind"] != "fileExists" {
			t.Errorf("exporting it again: %v", again)
		}
	}
	listed := b.send("/_ui/files/browse", `{"path":`+quote(dir)+`,"models":true}`, http.StatusOK)
	expect(t, listed["files"], `["Chargerfile","ac-22-1.6.yaml","acme-trio.yaml","x.yaml"]`)
}
