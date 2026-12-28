package webui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/store"
)

func TestLogsContinueWhereTheyWereRead(t *testing.T) {
	north := &process{name: "North", chargers: twoChargers}
	south := &process{name: "South", chargers: twoChargers}
	b, dir := lifecycleTab(t, north, south)
	write := func(site, text string) {
		t.Helper()
		f, err := os.OpenFile(store.LogPath(dir, site), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	read := func(request string, cursor any) (string, any) {
		t.Helper()
		state, _ := json.Marshal(cursor)
		got := b.send("/_ui/logs", strings.Replace(request, "READ", string(state), 1), http.StatusOK)
		var lines []string
		for _, line := range got["lines"].([]any) {
			l := line.(map[string]any)
			lines = append(lines, fmt.Sprintf("%s/%s %s %s", l["site"], l["id"], l["kind"], l["text"]))
		}
		return strings.Join(lines, "\n"), got["read"]
	}
	write("North", "2026-01-02T15:04:05.000Z CP-1 | connected\n2026-01-02T15:04:07.000Z CP-1 > [2,\"7\",\"Heartbeat\",{}]\n")
	write("South", "2026-01-02T15:04:06.000Z CP-1 | connected\n")
	text, cursor := read(`{"read":READ}`, nil)
	if text != "North/CP-1 event connected\nSouth/CP-1 event connected\nNorth/CP-1 sent [2,\"7\",\"Heartbeat\",{}]" {
		t.Errorf("first: %s", text)
	}
	// Half a line waits for its end.
	write("North", "2026-01-02T15:04:08.000Z CP-2 < [3,")
	if text, cursor = read(`{"read":READ}`, cursor); text != "" {
		t.Errorf("half a line: %s", text)
	}
	write("North", "\"7\",{}]\n")
	if text, _ = read(`{"read":READ}`, cursor); text != `North/CP-2 received [3,"7",{}]` {
		t.Errorf("then: %s", text)
	}
	if text, _ = read(`{"site":"North","id":"CP-2","read":READ}`, nil); text != `North/CP-2 received [3,"7",{}]` {
		t.Errorf("one charger: %s", text)
	}
	// Rotation loses nothing.
	if err := os.Rename(store.LogPath(dir, "North"), store.LogPath(dir, "North")+".1"); err != nil {
		t.Fatal(err)
	}
	write("North", "2026-01-02T15:04:09.000Z CP-1 | again\n")
	if text, _ = read(`{"site":"North","read":READ}`, cursor); text != "North/CP-2 received [3,\"7\",{}]\nNorth/CP-1 event again" {
		t.Errorf("rotated: %s", text)
	}
	if got := b.send("/_ui/logs", `{"site":"../North"}`, http.StatusNotFound); got["kind"] != "not_found" {
		t.Errorf("unknown site: %v", got)
	}
}

func TestLogsHideSecrets(t *testing.T) {
	const same = ""
	for message, want := range map[string]string{
		`[2,"1","Authorize",{"idTag":"04A1"}]`:                                                                                       same,
		`[2,"1","Authorize",{"idToken":{"idToken":"04A1","type":"ISO14443"}}]`:                                                       same,
		`[2,"1","ChangeConfiguration",{"key":"HeartbeatInterval","value":"30"}]`:                                                     same,
		`[2,"1","UpdateFirmware",{"location":"https://files.example.org/fw.bin"}]`:                                                   same,
		`[2,"1","ChangeConfiguration",{"key":"AuthorizationKey","value":"s3cret"}]`:                                                  `[2,"1","ChangeConfiguration",{"key":"AuthorizationKey","value":"•••"}]`,
		`[3,"1",{"configurationKey":[{"key":"AuthorizationKey","readonly":false,"value":"s3cret"}]}]`:                                `[3,"1",{"configurationKey":[{"key":"AuthorizationKey","readonly":false,"value":"•••"}]}]`,
		`[2,"1","SetVariables",{"setVariableData":[{"attributeValue":"s3cret","variable":{"name":"BasicAuthPassword"}}]}]`:           `[2,"1","SetVariables",{"setVariableData":[{"attributeValue":"•••","variable":{"name":"BasicAuthPassword"}}]}]`,
		`[2,"1","NotifyReport",{"reportData":[{"variable":{"name":"BasicAuthPassword"},"variableAttribute":[{"value":"s3cret"}]}]}]`: `[2,"1","NotifyReport",{"reportData":[{"variable":{"name":"BasicAuthPassword"},"variableAttribute":[{"value":"•••"}]}]}]`,
		`[2,"1","SetNetworkProfile",{"connectionData":{"vpn":{"key":"s3cret","password":"s3cret","user":"u"}}}]`:                     `[2,"1","SetNetworkProfile",{"connectionData":{"vpn":{"key":"•••","password":"•••","user":"u"}}}]`,
		`[2,"1","GetDiagnostics",{"location":"ftp://user:s3cret@files.example.org/in/"}]`:                                            `[2,"1","GetDiagnostics",{"location":"ftp://•••@files.example.org/in/"}]`,
		`[2,"1","GetLog",{"log":{"remoteLocation":"https://files.example.org/a?X-Signature=s3cret&b=1"}}]`:                           `[2,"1","GetLog",{"log":{"remoteLocation":"https://files.example.org/a?•••"}}]`,
		`[2,"1","DataTransfer",{"vendorId":"v","data":"{\"login\":{\"password\":\"s3cret\"},\"n\":1.0}"}]`:                           `[2,"1","DataTransfer",{"data":"{\"login\":{\"password\":\"•••\"},\"n\":1.0}","vendorId":"v"}]`,
		`[2,"1","ChangeConfiguration",{"key":"AuthorizationKey","value":"s3cret"`:                                                    `•••`,
	} {
		if want == same {
			want = message
		}
		if got := hideSecrets(message); got != want {
			t.Errorf("%s\n got %s\nwant %s", message, got, want)
		}
	}
}
