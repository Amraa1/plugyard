package ocpp201

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
	"github.com/Amraa1/plugyard/internal/upload"
)

const (
	firmwareNotification = "FirmwareStatusNotification"
	firmwareBootReason   = "FirmwareUpdate"
)

type transferStatus struct {
	Status    string `json:"status"`
	RequestID *int   `json:"requestId,omitempty"`
}

// Only the original InstallRebooting notification initiates a reboot. A
// response to TriggerMessage may repeat that same wire status.
type firmwareActivation struct {
	transferStatus
	update *firmwareUpdate
}

type transferRetry struct {
	Retries       int `json:"retries"`
	RetryInterval int `json:"retryInterval"`
}

func (r transferRetry) valid() bool {
	return r.Retries >= 0 && r.RetryInterval >= 0 && int64(r.RetryInterval) <= math.MaxInt64/int64(time.Second)
}

func (r *transferRetry) next(now time.Time) (time.Time, bool) {
	if r.Retries == 0 {
		return time.Time{}, false
	}
	r.Retries--
	return now.Add(time.Duration(r.RetryInterval) * time.Second), true
}

type firmwareRequest struct {
	transferRetry
	RequestID *int `json:"requestId"`
	Firmware  struct {
		Location    string     `json:"location"`
		RetrieveAt  *time.Time `json:"retrieveDateTime"`
		InstallAt   time.Time  `json:"installDateTime"`
		Certificate *string    `json:"signingCertificate"`
		Signature   *string    `json:"signature"`
	} `json:"firmware"`
}

type firmwarePhase int

const (
	waitingForDownload firmwarePhase = iota
	downloadingFirmware
	waitingForInstall
	installingFirmware
	activatingFirmware
)

type firmwareUpdate struct {
	id        int
	location  string
	signed    bool
	attempted bool
	installAt time.Time
	phase     firmwarePhase
	until     time.Time
	retry     transferRetry
}

func (c *Charger) updateFirmware(req firmwareRequest) (any, *ocppj.CallError) {
	f := req.Firmware
	location, locationErr := url.Parse(f.Location)
	if req.RequestID == nil || *req.RequestID < 0 || f.RetrieveAt == nil ||
		locationErr != nil || !location.IsAbs() ||
		(location.Hostname() == "" && location.Opaque == "" && location.Scheme != "file") ||
		utf8.RuneCountInString(f.Location) > 512 || !req.valid() {
		return nil, constraint("UpdateFirmware needs a requestId, firmware location, retrieveDateTime, and valid retry values")
	}
	if (f.Certificate == nil) != (f.Signature == nil) {
		return answerStatus("Rejected"), nil
	}
	if f.Certificate != nil && (strings.TrimSpace(*f.Certificate) == "" || strings.TrimSpace(*f.Signature) == "" ||
		utf8.RuneCountInString(*f.Certificate) > 5500 || utf8.RuneCountInString(*f.Signature) > 800) {
		return nil, constraint("firmware signing certificate and signature must be nonempty and within their length limits")
	}
	c.transferRequests.Lock()
	c.mu.Lock()
	defer c.mu.Unlock()
	status := "Accepted"
	if old := c.firmware; old != nil {
		if old.phase >= installingFirmware {
			c.transferRequests.Unlock()
			return answerStatus("Rejected"), nil
		}
		status = "AcceptedCanceled"
	}
	c.acceptingTransfer = firmwareNotification
	return c.transferReply(answerStatus(status), func() {
		now := time.Now()
		if c.firmware != nil {
			c.setFirmwareMaintenance(false, now)
		}
		t := &firmwareUpdate{
			id: *req.RequestID, location: f.Location, signed: f.Signature != nil,
			installAt: f.InstallAt, until: *f.RetrieveAt, retry: req.transferRetry,
		}
		c.firmware = t
		c.event("firmware: update requested from %s", upload.Redact(t.location))
		if t.until.After(now) {
			c.reportFirmware("DownloadScheduled", t.id)
		}
		c.stepFirmware(now)
	}), nil
}

// transferReply starts a request after its response has been written. Serialize
// transfer requests through the write so replacements see the accepted job.
func (c *Charger) transferReply(payload any, start func()) ocppj.Reply {
	return ocppj.Reply{Payload: payload, Complete: func(sent bool) {
		defer c.transferRequests.Unlock()
		c.mu.Lock()
		defer c.mu.Unlock()
		c.acceptingTransfer = ""
		if sent && !c.killed && !c.sim.PoweredOff() {
			start()
		}
	}}
}

func (c *Charger) reportFirmware(status string, id int) {
	c.lastFirmwareStatus = transferStatus{Status: status, RequestID: &id}
	c.queueCall(firmwareNotification, c.lastFirmwareStatus)
}

func (c *Charger) firmwareStatus() transferStatus {
	if c.lastFirmwareStatus.Status == "" || c.lastFirmwareStatus.Status == "Installed" {
		return transferStatus{Status: "Idle"}
	}
	return c.lastFirmwareStatus
}

func (c *Charger) setFirmwareMaintenance(updating bool, now time.Time) {
	if c.firmwareMaintenance == updating {
		return
	}
	c.firmwareMaintenance = updating
	for _, k := range c.sim.Connectors {
		k.Updating = updating
		if updating && k.Tx == nil {
			outlet := c.outlets[k]
			outlet.autoAuth = nil
			c.finish(outlet, now, "", "")
		}
	}
	c.reportStatuses(now)
}

func (c *Charger) stepFirmware(now time.Time) {
	t := c.firmware
	if t == nil || c.acceptingTransfer == firmwareNotification || now.Before(t.until) {
		return
	}
	switch t.phase {
	case waitingForDownload:
		t.phase = downloadingFirmware
		t.until = now.Add(time.Duration(float64(c.cfg.Timing.Download) / c.cfg.Speed))
		if !t.attempted {
			t.attempted = true
			c.reportFirmware("Downloading", t.id)
		}
	case downloadingFirmware:
		if c.failing[core.FailDownload] {
			if next, ok := t.retry.next(now); ok {
				c.event("firmware: download failed, will retry at %s", next.UTC().Format(time.RFC3339))
				t.phase, t.until = waitingForDownload, next
				return
			}
			c.finishFirmwareFailure(t, core.FailDownload, "DownloadFailed", now)
			return
		}
		c.reportFirmware("Downloaded", t.id)
		if t.signed {
			if c.failing[core.FailSignature] {
				c.finishFirmwareFailure(t, core.FailSignature, "InvalidSignature", now)
				c.firmwareSecurityEvent("InvalidFirmwareSignature", now)
				return
			}
			c.reportFirmware("SignatureVerified", t.id)
		}
		t.phase, t.until = waitingForInstall, t.installAt
		if t.installAt.After(now) {
			c.reportFirmware("InstallScheduled", t.id)
		} else {
			c.beginFirmwareInstall(t, now)
		}
	case waitingForInstall:
		c.beginFirmwareInstall(t, now)
	case installingFirmware:
		if c.failing[core.FailInstall] {
			c.finishFirmwareFailure(t, core.FailInstall, "InstallationFailed", now)
			return
		}
		if version := core.FirmwareVersionFromLocation(t.location); version != "" {
			c.sim.Firmware = version
		}
		t.phase = activatingFirmware
		c.save(now)
		c.lastFirmwareStatus = transferStatus{Status: "InstallRebooting", RequestID: &t.id}
		c.queueCall(firmwareNotification, firmwareActivation{c.lastFirmwareStatus, t})
		// Let the CSMS see the impending reboot, but finish the physical
		// update even if the connection or its acknowledgement is lost.
		t.until = now.Add(c.cfg.Timing.CallTimeout)
	case activatingFirmware:
		if c.beginFirmwareReboot(t) && c.conn != nil {
			signal(c.reboot)
		}
	}
}

func (c *Charger) beginFirmwareReboot(t *firmwareUpdate) bool {
	if c.firmware != t || c.bootReason == firmwareBootReason {
		return false
	}
	c.bootReason = firmwareBootReason
	c.event("firmware: rebooting to activate %s", c.sim.FirmwareVersion(c.cfg.Model.Firmware))
	return true
}

func (c *Charger) beginFirmwareInstall(t *firmwareUpdate, now time.Time) {
	c.setFirmwareMaintenance(true, now)
	if c.busy(model.Place{}) {
		return
	}
	t.phase = installingFirmware
	t.until = now.Add(time.Duration(float64(c.cfg.Timing.Install) / c.cfg.Speed))
	c.reportFirmware("Installing", t.id)
}

func (c *Charger) finishFirmwareFailure(t *firmwareUpdate, step, status string, now time.Time) {
	delete(c.failing, step)
	c.firmware = nil
	c.setFirmwareMaintenance(false, now)
	c.event("firmware: %s", status)
	c.reportFirmware(status, t.id)
}

func (c *Charger) firmwareBooted(now time.Time) {
	t := c.firmware
	c.firmware = nil
	c.setFirmwareMaintenance(false, now)
	c.reportFirmware("Installed", t.id)
	if t.signed {
		c.firmwareSecurityEvent("FirmwareUpdated", now)
	}
}

func (c *Charger) firmwareSecurityEvent(kind string, now time.Time) {
	c.event("security: %s", kind)
	c.queueCall("SecurityEventNotification", &securityEvent{Type: kind, Timestamp: now.UTC()})
	c.save(now)
}

func (c *Charger) Fail(step string) (string, error) {
	var outcome string
	switch step {
	case core.FailDownload:
		outcome = "the next firmware download will fail"
	case core.FailInstall:
		outcome = "the next firmware installation will fail"
	case core.FailUpload:
		outcome = "the next diagnostics upload will fail"
	case core.FailSignature:
		outcome = "the next firmware signature check will fail"
	default:
		return "", fmt.Errorf("unknown step %q: want %s", step, strings.Join(core.Failures, ", "))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sim.PoweredOff() {
		return "", core.ErrOff
	}
	if c.failing[step] {
		return "", errors.New(outcome + " already")
	}
	c.failing[step] = true
	c.event("%s", outcome)
	return outcome, nil
}
