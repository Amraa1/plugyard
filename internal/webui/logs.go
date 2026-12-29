package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/sitelog"
	"github.com/Amraa1/plugyard/internal/store"
)

const (
	// recentLog is how much of the logs a page starts with, shared by the
	// sites. A page that is further behind than that starts again.
	recentLog = 2 << 20
	// maxLogLines is how many lines one answer has at most.
	maxLogLines = 5000
)

type logLine struct {
	Site string `json:"site"`
	ID   string `json:"id"`
	Time string `json:"time"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	when time.Time
}

// newLogLine hides what the browser must not get.
func newLogLine(site string, e charger.Entry) logLine {
	line := logLine{Site: site, ID: e.ChargePointID, Time: e.Time.Format(sitelog.TimeLayout), when: e.Time}
	switch e.Kind {
	case charger.MessageSent:
		line.Kind, line.Text = "sent", hideSecrets(e.Text)
	case charger.MessageReceived:
		line.Kind, line.Text = "received", hideSecrets(e.Text)
	default:
		line.Kind, line.Text = "event", hideCredentials(hideURLs(e.Text))
	}
	return line
}

type logRequest struct {
	// Site and ID leave out the other sites and chargers when given.
	Site string `json:"site"`
	ID   string `json:"id"`
	// Read is how far each site's log was read, as in the last answer.
	Read map[string]int64 `json:"read"`
}

type logAnswer struct {
	Lines []logLine        `json:"lines"`
	Read  map[string]int64 `json:"read"`
	// Skipped reports older lines that are not among these.
	Skipped bool `json:"skipped"`
}

// serveLogs reads what the sites have logged since the last answer. Reading
// files does not involve the sites, so a slow or paused page cannot affect
// the simulation.
func (l *liveInventory) serveLogs(w http.ResponseWriter, r *http.Request) {
	var request logRequest
	if !readRequest(w, r, &request) {
		return
	}
	dir, err := datadir.Path()
	if err != nil {
		writeFailure(w, err)
		return
	}
	sites, err := l.logSites(r.Context())
	if err != nil {
		writeFailure(w, err)
		return
	}
	if request.Site != "" {
		if !slices.Contains(sites, request.Site) {
			writeFailure(w, &operations.Error{Kind: operations.NotFound, Err: errors.New("no such site")})
			return
		}
		sites = []string{request.Site}
	}
	writeJSON(w, http.StatusOK, readLogs(dir, sites, request))
}

// logSites names the sites that are listed now, so that a request cannot
// name another file.
func (l *liveInventory) logSites(ctx context.Context) ([]string, error) {
	l.mu.Lock()
	sites := l.sites
	l.mu.Unlock()
	if sites == nil {
		var err error
		if sites, err = l.refresh(ctx); err != nil {
			return nil, err
		}
	}
	var names []string
	for _, site := range sites {
		if site.Name != "" {
			names = append(names, site.Name)
		}
	}
	return names, nil
}

func readLogs(dir string, sites []string, request logRequest) logAnswer {
	answer := logAnswer{Lines: []logLine{}, Read: map[string]int64{}}
	type entry struct {
		charger.Entry
		site string
	}
	var entries []entry
	for _, site := range sites {
		source := sitelog.Source{Path: store.LogPath(dir, site)}
		if info, err := os.Lstat(source.Path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if request.ID != "" {
			source.Wanted = func(e charger.Entry) bool { return e.ChargePointID == request.ID }
		}
		share := int64(recentLog / len(sites))
		var lines []charger.Entry
		offset, known := request.Read[site]
		source.Offset = max(0, offset)
		if known && source.Behind() <= recentLog {
			lines = source.More()
		} else {
			var more bool
			lines, more = source.Recent(share)
			answer.Skipped = answer.Skipped || more
		}
		answer.Read[site] = source.Offset
		for _, e := range lines {
			entries = append(entries, entry{e, site})
		}
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return a.Time.Compare(b.Time) })
	if len(entries) > maxLogLines {
		entries = entries[len(entries)-maxLogLines:]
		answer.Skipped = true
	}
	for _, e := range entries {
		answer.Lines = append(answer.Lines, newLogLine(e.site, e.Entry))
	}
	return answer
}

// hidden stands for a value that the browser never gets.
const hidden = "•••"

// The names of OCPP settings and fields that hold a password or a key.
var secretName = regexp.MustCompile(`(?i)password|passwd|passphrase|secret|authorizationkey|privatekey|token$`)

// hideSecrets replaces passwords, keys and the credentials within addresses
// in an OCPP message. A message without any keeps its exact text. Tags stay,
// since they are what a test of authorization is about.
func hideSecrets(text string) string {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var message any
	if err := decoder.Decode(&message); err != nil {
		// Without its structure, a secret in it cannot be found.
		if secretName.MatchString(text) {
			return hidden
		}
		return hideCredentials(text)
	}
	changed := false
	message = hideIn(message, &changed)
	if !changed {
		return text
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(message); err != nil {
		return hidden
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func hideIn(value any, changed *bool) any {
	switch value := value.(type) {
	case string:
		safe := hideCredentials(value)
		// A vendor's message can carry JSON as text.
		if trimmed := strings.TrimSpace(value); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			safe = hideSecrets(value)
		}
		if safe != value {
			*changed = true
			return safe
		}
	case []any:
		for i := range value {
			value[i] = hideIn(value[i], changed)
		}
	case map[string]any:
		// A setting names itself beside its value: "key" in OCPP 1.6 and
		// "variable" in 2.0.1, where a report nests the value deeper.
		name, _ := value["key"].(string)
		if variable, ok := value["variable"].(map[string]any); ok {
			name, _ = variable["name"].(string)
		}
		secret := secretName.MatchString(name)
		for field, inner := range value {
			_, isText := inner.(string)
			switch {
			case isText && inner != "" && (secretName.MatchString(field) && field != "idToken" || secret && (field == "value" || field == "attributeValue" || field == "actualValue")):
				value[field] = hidden
				*changed = true
			case secret && field == "variableAttribute":
				attributes, _ := inner.([]any)
				for _, attribute := range attributes {
					if attribute, ok := attribute.(map[string]any); ok && attribute["value"] != nil {
						attribute["value"] = hidden
						*changed = true
					}
				}
			case field == "vpn":
				if vpn, ok := inner.(map[string]any); ok && vpn["key"] != nil {
					vpn["key"] = hidden
					*changed = true
				}
				hideIn(inner, changed)
			default:
				value[field] = hideIn(inner, changed)
			}
		}
	}
	return value
}

var address = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"']+`)

// hideCredentials takes the user, the password and the query out of every
// address in a text. A query can hold a signature that opens a file.
func hideCredentials(text string) string {
	return address.ReplaceAllStringFunc(text, func(found string) string {
		u, err := url.Parse(found)
		if err != nil {
			scheme, _, _ := strings.Cut(found, "://")
			return scheme + "://" + hidden
		}
		if u.User == nil && u.RawQuery == "" {
			return found
		}
		scheme, rest, _ := strings.Cut(found, "://")
		rest, _, query := strings.Cut(rest, "?")
		authority, path, slash := strings.Cut(rest, "/")
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			authority = hidden + authority[at:]
		}
		if slash {
			authority += "/" + path
		}
		if query {
			authority += "?" + hidden
		}
		return scheme + "://" + authority
	})
}
