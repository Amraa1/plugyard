package webui

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/internal/store"
)

// pending tells whether Plugyard has a site for a file, but with other
// settings than the file has now.
func pending(ctx context.Context, site *sitefile.Site, saved bool) bool {
	dir, err := datadir.Path()
	if err != nil {
		return false
	}
	if !store.Exists(dir, site.Name) {
		return saved // Under the name that the file had before.
	}
	return !operations.SameAsSaved(ctx, dir, operations.SiteDefinition(site))
}

type chargerChange struct {
	ID       string   `json:"id"`
	Settings []string `json:"settings"`
}

// reviewView holds names of settings and never their values, which could be
// secrets.
type reviewView struct {
	Site     string          `json:"site"`
	Saved    bool            `json:"saved"`
	Running  bool            `json:"running"`
	From     string          `json:"from,omitempty"`
	Renamed  []string        `json:"renamed"`
	Added    []string        `json:"added"`
	Removed  []string        `json:"removed"`
	Reset    []string        `json:"reset"`
	Changed  []chargerChange `json:"changed"`
	Settings []string        `json:"settings"`
	Starts   int             `json:"starts"`
	Token    string          `json:"token"`
}

// token stands for a reviewed state. The key keeps it from telling anything
// about the settings it is made from.
func (f *projectFiles) token(fingerprint string) string {
	mac := hmac.New(sha256.New, f.key)
	mac.Write([]byte(fingerprint))
	return hex.EncodeToString(mac.Sum(nil))
}

// reviewed reads a site file and compares it with the saved site.
func (l *liveInventory) reviewed(ctx context.Context, path string) (string, operations.Definition, operations.Review, error) {
	var def operations.Definition
	var review operations.Review
	p, _, err := l.files.project(path)
	if err != nil {
		return "", def, review, err
	}
	site, err := loadSite(p.Path)
	if err != nil {
		return "", def, review, err
	}
	dir, err := datadir.Path()
	if err != nil {
		return "", def, review, err
	}
	def = operations.SiteDefinition(site)
	review, err = operations.ReviewSite(ctx, dir, def)
	return dir, def, review, err
}

// serveReview says what applying a site file would change.
func (l *liveInventory) serveReview(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	_, _, review, err := l.reviewed(r.Context(), form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	list := func(names []string) []string { return append([]string{}, names...) }
	view := reviewView{
		Site: review.Site, Saved: review.Saved, Running: review.Running, From: review.From, Renamed: list(review.Renamed),
		Added: list(review.Added), Removed: list(review.Removed), Reset: list(review.Reset), Changed: []chargerChange{},
		Settings: list(review.Settings), Starts: review.Starts, Token: l.files.token(review.Fingerprint),
	}
	for _, c := range review.Changed {
		view.Changed = append(view.Changed, chargerChange(c))
	}
	writeJSON(w, http.StatusOK, view)
}

// serveApply stops the site of a file and brings it up from the file, if both
// are still as the user reviewed them.
func (l *liveInventory) serveApply(w http.ResponseWriter, r *http.Request) {
	var form struct {
		pathRequest
		Token string `json:"token"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		dir, def, review, err := l.reviewed(ctx, form.Path)
		if err != nil {
			return nil, err
		}
		result := map[string]any{"site": review.Site, "result": "started"}
		if !hmac.Equal([]byte(l.files.token(review.Fingerprint)), []byte(form.Token)) {
			result["result"] = "outdated"
			return result, nil
		}
		info, saved, err := operations.ApplyReviewed(ctx, dir, def, review.Fingerprint)
		switch {
		case saved && err != nil:
			// The file is applied, so a failed start is not a failure to apply.
			result["result"], result["startError"] = "saved", hideURLs(err.Error())
		case errors.Is(err, operations.ErrReviewOutdated) && !review.Running:
			result["result"] = "outdated"
		case err != nil:
			return nil, err
		case info.Site == "":
			result["result"] = "all_declared_stopped"
		}
		return result, nil
	})
}
