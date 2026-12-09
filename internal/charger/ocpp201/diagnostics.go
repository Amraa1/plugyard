package ocpp201

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
	"github.com/Amraa1/plugyard/internal/upload"
)

const logNotification = "LogStatusNotification"

type logRequest struct {
	transferRetry
	RequestID *int   `json:"requestId"`
	LogType   string `json:"logType"`
	Log       struct {
		Location string    `json:"remoteLocation"`
		From     time.Time `json:"oldestTimestamp"`
		To       time.Time `json:"latestTimestamp"`
	} `json:"log"`
}

type logUpload struct {
	id                int
	location, name    string
	from, to, next    time.Time
	peer              netip.Addr
	retry             transferRetry
	cancel            context.CancelFunc
	started, finished bool
	err               error
}

func (c *Charger) getLog(req logRequest) (any, *ocppj.CallError) {
	log := req.Log
	location, locationErr := url.Parse(log.Location)
	if req.RequestID == nil || *req.RequestID < 0 || locationErr != nil || !location.IsAbs() || location.Hostname() == "" ||
		utf8.RuneCountInString(log.Location) > 512 || !req.valid() {
		return nil, constraint("GetLog needs a requestId, remoteLocation, and valid retry values")
	}
	if req.LogType == "SecurityLog" || (!log.To.IsZero() && log.From.After(log.To)) ||
		!slices.Contains(upload.Schemes, strings.ToLower(location.Scheme)) {
		return answerStatus("Rejected"), nil
	}
	if req.LogType != "DiagnosticsLog" {
		return nil, constraint("logType must be DiagnosticsLog or SecurityLog")
	}
	c.transferRequests.Lock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		c.transferRequests.Unlock()
		return answerStatus("Rejected"), nil
	}
	status := "Accepted"
	if c.logUpload != nil {
		status = "AcceptedCanceled"
	}
	t := &logUpload{
		id: *req.RequestID, location: log.Location, name: diagnosticsName(c.cfg.ID, time.Now()),
		from: log.From, to: log.To, peer: c.conn.RemoteAddr(), retry: req.transferRetry,
	}
	c.acceptingTransfer = logNotification
	return c.transferReply(struct {
		Status   string `json:"status"`
		Filename string `json:"filename"`
	}{status, t.name}, func() {
		if old := c.logUpload; old != nil {
			if old.cancel != nil {
				old.cancel()
			}
			c.reportLog("AcceptedCanceled", old.id)
		}
		c.logUpload = t
		c.event("diagnostics: the CSMS asked for %s to be uploaded to %s", t.name, upload.Redact(t.location))
		c.stepLog(time.Now())
	}), nil
}

func diagnosticsName(id string, now time.Time) string {
	// The charge point ID is part of the filename, which must be a single
	// path component and safe to send in both HTTP URLs and FTP commands.
	id = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, id)
	return fmt.Sprintf("diagnostics-%s-%s.log", id[:min(len(id), 200)], now.UTC().Format("20060102T150405.000000000Z"))
}

func (c *Charger) reportLog(status string, id int) {
	c.queueCall(logNotification, transferStatus{Status: status, RequestID: &id})
}

func (c *Charger) logStatus() transferStatus {
	if t := c.logUpload; t != nil {
		return transferStatus{Status: "Uploading", RequestID: &t.id}
	}
	return transferStatus{Status: "Idle"}
}

func (c *Charger) stepLog(now time.Time) {
	t := c.logUpload
	if t == nil || c.acceptingTransfer == logNotification || now.Before(t.next) || c.runCtx.Err() != nil {
		return
	}
	if t.cancel != nil {
		if t.finished {
			t.cancel = nil
			c.finishLogAttempt(t, now, t.err)
		}
		return
	}
	if !t.started {
		t.started = true
		c.reportLog("Uploading", t.id)
	}
	if c.failing[core.FailUpload] {
		c.finishLogAttempt(t, now, errors.New("it was told to fail"))
		if c.logUpload == nil {
			delete(c.failing, core.FailUpload)
		}
		return
	}
	ctx, cancel := context.WithTimeout(c.runCtx, c.cfg.Timing.UploadTimeout)
	t.cancel, t.finished, t.err = cancel, false, nil
	go c.uploadLog(ctx, cancel, t)
}

func (c *Charger) uploadLog(ctx context.Context, cancel context.CancelFunc, t *logUpload) {
	defer cancel()
	data, err := c.cfg.DiagnosticsLog(t.from, t.to)
	if err == nil && ctx.Err() == nil {
		policy := upload.Policy{
			CSMS: t.peer, Allow: c.cfg.AllowUploads, InsecureSkipVerify: c.cfg.UploadsInsecureSkipVerify,
			Notice: func(text string) { c.event("diagnostics: %s", text) },
		}
		err = upload.SendLog(ctx, policy, t.location, t.name, data)
	} else if err == nil {
		err = ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.logUpload == t {
		t.finished, t.err = true, err
		c.stepLog(time.Now())
	}
}

func (c *Charger) finishLogAttempt(t *logUpload, now time.Time, err error) {
	if err != nil {
		c.event("diagnostics: upload failed: %v", err)
		if next, ok := t.retry.next(now); ok {
			t.next = next
			c.event("diagnostics: retrying at %s", next.UTC().Format(time.RFC3339))
			return
		}
		c.reportLog("UploadFailure", t.id)
	} else {
		c.event("diagnostics: %s uploaded", t.name)
		c.reportLog("Uploaded", t.id)
	}
	c.logUpload = nil
}
