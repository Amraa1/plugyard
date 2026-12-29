package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const chargerfile = "vendor: Acme\nmodel: Duo\nfirmware: 1.0.0\nconnectors: [{ id: 1, type: CCS2, maxPower: 50kW }]\n"

func edit(t *testing.T, path string) *Text {
	t.Helper()
	text, err := ReadText(path, []byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestSecretsNeverReachTheEditorAndSurviveIt(t *testing.T) {
	source := `# csms password: from-comment
name: Depot
csms:
  url: "wss://user:in-url@example.com/ocpp"
  password: &p 'it''s-single'
chargers:
  a:
    model: ./m.yaml
    id: A
    csms: { password: "esc\"aped" }
    ocppConfig: { AuthorizationKey: plain-key, HeartbeatInterval: 60 }
  b:
    model: ./m.yaml
    id: B
    csms: { password: "${KEEP}", url: "ws://x/?token=in-query" }
    ocppConfig: { AuthorizationKey: { value: nested-key, readonly: true } }
  c:
    model: ./m.yaml
    id: C
    csms: { password: "${KEEP:-fallback-secret}" }
  d: { model: ./m.yaml, id: D, csms: { password: *p } }
`
	path := filepath.Join(t.TempDir(), "site.yaml")
	write(t, path, source)
	text := edit(t, path)
	for _, secret := range []string{"from-comment", "in-url", "s-single", "aped", "plain-key", "in-query", "nested-key", "fallback-secret"} {
		if strings.Contains(text.Shown, secret) {
			t.Errorf("%q is shown:\n%s", secret, text.Shown)
		}
	}
	for _, kept := range []string{`"${KEEP}"`, "HeartbeatInterval: 60", "readonly: true", "*p"} {
		if !strings.Contains(text.Shown, kept) {
			t.Errorf("%q is not shown:\n%s", kept, text.Shown)
		}
	}
	if back, problems := text.Restore(text.Shown); back != source || problems != nil {
		t.Errorf("restored %v:\n%s", problems, back)
	}
	// A mark can be quoted, and one that nothing stands behind is refused.
	mark := markForm.FindString(text.Shown[strings.Index(text.Shown, "AuthorizationKey"):])
	if back, _ := text.Restore(strings.Replace(text.Shown, mark, `"`+mark+`"`, 1)); back != source {
		t.Errorf("a quoted mark gives:\n%s", back)
	}
	if _, problems := text.Restore("a: 1\nb: •••00000000\n"); len(problems) != 1 || problems[0].Line != 2 {
		t.Errorf("an unknown mark gives %v", problems)
	}

	// What cannot be hidden is not shown.
	write(t, path, "name: x\ncsms:\n  password: |\n    block\n")
	if text, err := ReadText(path, nil); err == nil {
		t.Errorf("shown:\n%s", text.Shown)
	}
}

func TestAnEditedFileIsReplacedWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.yaml")
	write(t, path, "\ufeffname: a\r\nspeed: 1\r\n")
	text := edit(t, path)
	if text.Shown != "name: a\nspeed: 1\n" {
		t.Errorf("shown as %q", text.Shown)
	}
	if err := text.Replace(path, "name: b\nspeed: 1\n"); err != nil || read(t, path) != "\ufeffname: b\r\nspeed: 1\r\n" {
		t.Errorf("%v: %q", err, read(t, path))
	}
	if err := text.Replace(path, "name: c\n"); !errors.Is(err, ErrChanged) {
		t.Errorf("replacing a changed file: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("the folder has %v", entries)
	}
}

func TestProblemsHaveTheirLines(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "m.yaml"), chargerfile)
	good := "name: Depot\ncsms: { url: ws://localhost }\nchargers:\n  a:\n    model: ./m.yaml\n    id: A\n"
	for _, c := range []struct {
		text string
		want []int
		says string
	}{
		{good, nil, ""},
		{good + "    colour: red\n", []int{7}, `chargers.a: there is no setting "colour"`},
		{good + "    count: many\n", []int{7}, `chargers.a: "many" has the wrong form`},
		{strings.Replace(good, "m.yaml", "gone.yaml", 1), []int{5}, "chargers.a: model:"},
		{good + "speed: 0\n", []int{7}, "speed must be above 0"},
		{good + "  - x\n", []int{3}, "line "},
		{strings.Replace(good, "Depot", "${PLUGYARD_TEST_UNSET}", 1), []int{1}, "PLUGYARD_TEST_UNSET is not set"},
		{strings.Replace(good, "Depot", "${PLUGYARD_TEST_UNSET}", 1) + "speed: -1\n", []int{1, 7}, "is not set"},
		{strings.Replace(good, "ws://localhost", `"${PLUGYARD_TEST_UNSET}"`, 1), []int{2}, "is not set"},
	} {
		var lines []int
		problems := CheckSite(c.text, dir)
		for _, p := range problems {
			lines = append(lines, p.Line)
			if p.Warning != strings.Contains(p.Message, "is not set") {
				t.Errorf("%+v", p)
			}
		}
		if !reflect.DeepEqual(lines, c.want) || c.says != "" && !strings.Contains(problems[0].Message, c.says) {
			t.Errorf("%s\ngives %+v, not lines %v", c.text, problems, c.want)
		}
	}
}
