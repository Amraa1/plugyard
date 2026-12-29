// Package ocpp201 adapts the charger core to OCPP 2.0.1.
package ocpp201

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/core"
	model "github.com/Amraa1/plugyard/internal/model/definition"
	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
)

var Protocol = core.Protocol{
	Version: model.OCPP201, Reported: model.OCPP201,
	VendorLength: 50, ModelLength: 20, FirmwareLength: 50, TagLength: 36,
}

type Charger struct {
	cfg core.Config
	url string

	mu                  sync.Mutex
	sim                 core.Simulation
	runCtx              context.Context
	cancel              context.CancelFunc
	killed              bool
	conn                *ocppj.Conn
	bootReason          string
	bootStatus          string
	bootRetryAt         string
	heartbeat           time.Duration
	heartbeats          chan struct{}
	reboot              chan struct{}
	triggerBoot         chan struct{}
	wake                chan struct{}
	queue               []*outbound
	pendingAvailability []model.Place
	outlets             map[*core.Connector]*outlet
	profiles            []installedProfile
	nextRef             int
	nextSave            time.Time
	nextAligned         time.Time
	resets              map[int]bool
	nextEventID         int
	values              map[string]string
	overrides           map[string]string
	transferRequests    sync.Mutex
	acceptingTransfer   string
	firmware            *firmwareUpdate
	logUpload           *logUpload
	lastFirmwareStatus  transferStatus
	firmwareMaintenance bool
	failing             map[string]bool
	sent                atomic.Int64
	received            atomic.Int64
}

func New(cfg core.Config) (core.Runtime, error) {
	if strings.TrimSpace(cfg.ID) == "" {
		return nil, errors.New("the charge point ID is empty")
	}
	u, err := url.Parse(cfg.CSMS.URL)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		return nil, fmt.Errorf("invalid CSMS URL %q: give a ws:// or wss:// URL with a host", cfg.CSMS.URL)
	}
	if cfg.Speed < 0 {
		return nil, errors.New("the speed cannot be negative")
	}
	if cfg.Speed == 0 {
		cfg.Speed = 1
	}
	if problems := cfg.Declared.Check(cfg.Model, NormalizeFault); len(problems) != 0 {
		return nil, fmt.Errorf("its declared state does not fit: %w", errors.Join(problems...))
	}
	if cfg.Timing.CallTimeout <= 0 {
		cfg.Timing.CallTimeout = 30 * time.Second
	}
	if cfg.Timing.ReconnectMin <= 0 {
		cfg.Timing.ReconnectMin = time.Second
	}
	if cfg.Timing.ReconnectMax < cfg.Timing.ReconnectMin {
		cfg.Timing.ReconnectMax = max(30*time.Second, cfg.Timing.ReconnectMin)
	}
	if cfg.Timing.Tick <= 0 {
		cfg.Timing.Tick = time.Second
	}
	if cfg.Timing.Reboot <= 0 {
		cfg.Timing.Reboot = time.Second
	}
	if cfg.Timing.Download <= 0 {
		cfg.Timing.Download = 10 * time.Second
	}
	if cfg.Timing.Install <= 0 {
		cfg.Timing.Install = 10 * time.Second
	}
	if cfg.Timing.UploadTimeout <= 0 {
		cfg.Timing.UploadTimeout = time.Minute
	}
	c := &Charger{
		cfg: cfg, url: u.JoinPath(url.PathEscape(cfg.ID)).String(),
		sim: core.NewSimulation(cfg.Model, cfg.Speed), bootReason: "PowerUp",
		heartbeat: 300 * time.Second, heartbeats: make(chan struct{}, 1), reboot: make(chan struct{}, 1), triggerBoot: make(chan struct{}, 1),
		wake: make(chan struct{}, 1), outlets: make(map[*core.Connector]*outlet),
		values: baseValues(cfg.Model), overrides: make(map[string]string), resets: make(map[int]bool),
		failing: make(map[string]bool),
	}
	c.heartbeat = c.seconds("heartbeatInterval")
	for _, k := range c.sim.Connectors {
		c.outlets[k] = &outlet{Connector: k}
	}
	if err := c.restore(cfg.Restore); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Charger) ID() string  { return c.cfg.ID }
func (c *Charger) URL() string { return c.url }

func (c *Charger) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.mu.Lock()
	if !c.sim.PowerOn() {
		c.mu.Unlock()
		return errors.New("the charger has already been powered on once")
	}
	c.runCtx, c.cancel = ctx, cancel
	if c.killed {
		cancel()
	}
	if ctx.Err() == nil {
		c.arrive()
		c.save(time.Now())
	}
	c.mu.Unlock()
	c.event("powered on")
	simulated := make(chan struct{})
	go func() {
		defer close(simulated)
		c.simulate(ctx)
	}()
	c.sim.RunConnections(ctx, &c.mu, c.cfg.Timing, c.session, c.event)
	cancel()
	<-simulated
	c.mu.Lock()
	if !c.killed {
		now := time.Now()
		for _, k := range c.sim.Connectors {
			c.finish(c.outlets[k], now, "AbnormalCondition", "Other")
		}
		c.save(now)
	}
	c.sim.Powered = false
	c.mu.Unlock()
	return nil
}

func (c *Charger) Kill() {
	c.mu.Lock()
	c.killed = true
	cancel, conn := c.cancel, c.conn
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if conn != nil {
		conn.Drop()
	}
}

func (c *Charger) session(ctx context.Context) (bool, error) {
	if c.cfg.BeforeDial != nil {
		if err := c.cfg.BeforeDial(ctx); err != nil {
			return false, err
		}
	}
	dialCtx, cancel := context.WithTimeout(ctx, c.cfg.Timing.CallTimeout)
	conn, err := ocppj.Dial(dialCtx, c.url, ocppj.DialOptions{
		Options:     ocppj.Options{OnFrame: c.frame, Handler: c.handle},
		Subprotocol: "ocpp2.0.1", Username: c.cfg.ID, Password: c.cfg.CSMS.Password,
		InsecureSkipVerify: c.cfg.CSMS.InsecureSkipVerify,
	})
	cancel()
	if err != nil {
		c.recordConnectionFailure(err)
		return false, err
	}
	defer conn.Drop()
	if conn.Subprotocol() != "ocpp2.0.1" {
		return false, fmt.Errorf("the CSMS selected WebSocket subprotocol %q, want ocpp2.0.1", conn.Subprotocol())
	}
	c.mu.Lock()
	c.conn = conn
	c.sim.Connection = core.Connecting
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.conn = nil
		c.sim.Connection = core.Offline
		c.disconnect()
		c.mu.Unlock()
	}()

	sessionCtx, end := context.WithCancelCause(ctx)
	defer end(nil)
	go c.watchConnection(sessionCtx, conn, end)
	if err := c.boot(sessionCtx, conn); err != nil {
		return true, err
	}
	c.mu.Lock()
	c.sim.Connection = core.Online
	statuses := c.initialStatuses()
	signal(c.wake)
	c.mu.Unlock()
	for _, status := range statuses {
		if err := c.call(sessionCtx, conn, "StatusNotification", status, nil); err != nil {
			return true, err
		}
	}
	c.event("online")
	timer := time.NewTimer(c.heartbeatInterval())
	defer timer.Stop()
	var retry *time.Timer
	defer func() {
		if retry != nil {
			retry.Stop()
		}
	}()
	var retryAt <-chan time.Time
	for {
		select {
		case <-timer.C:
			if err := c.call(sessionCtx, conn, "Heartbeat", nil, nil); err != nil {
				return true, err
			}
			timer.Reset(c.heartbeatInterval())
		case <-c.heartbeats:
			timer.Reset(c.heartbeatInterval())
		case <-c.wake:
			c.autoAuthorize(sessionCtx)
			if retryAt != nil {
				continue
			}
			delay, err := c.sendNext(sessionCtx, conn)
			if err != nil {
				return true, err
			}
			if delay > 0 {
				retry = time.NewTimer(delay)
				retryAt = retry.C
			}
		case <-retryAt:
			retryAt = nil
			signal(c.wake)
		case <-sessionCtx.Done():
			timer.Stop()
			return true, context.Cause(sessionCtx)
		}
	}
}

func (c *Charger) autoAuthorize(ctx context.Context) {
	for _, connector := range c.sim.Connectors {
		c.mu.Lock()
		k := c.outlets[connector]
		expected := k.autoAuth
		k.autoAuth = nil
		c.mu.Unlock()
		if expected != nil {
			token := idToken{ID: c.cfg.Model.StartTag, Type: model.DefaultTagType}
			if _, err := c.startWithTag(ctx, k.Place, token, expected); err != nil {
				c.event("start on plug: %v", err)
			}
		}
	}
}

func (c *Charger) watchConnection(ctx context.Context, conn *ocppj.Conn, cancel context.CancelCauseFunc) {
	for {
		c.mu.Lock()
		offline := c.sim.NetworkDown
		c.mu.Unlock()
		if offline {
			cancel(core.ErrNetwork)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-conn.Done():
			cancel(conn.Err())
			return
		case <-c.reboot:
			cancel(core.ErrReboot)
			return
		case <-c.sim.NetworkChanged():
		}
	}
}

type stationIdentity struct {
	VendorName      string `json:"vendorName"`
	Model           string `json:"model"`
	FirmwareVersion string `json:"firmwareVersion,omitempty"`
}

type bootRequest struct {
	Reason          string          `json:"reason"`
	ChargingStation stationIdentity `json:"chargingStation"`
}

func (c *Charger) boot(ctx context.Context, conn *ocppj.Conn) error {
	c.mu.Lock()
	reason := c.bootReason
	req := c.bootMessage(reason)
	c.mu.Unlock()
	if reason == "" {
		return nil
	}
	for {
		var response struct {
			Status   string `json:"status"`
			Interval int    `json:"interval"`
		}
		if err := c.call(ctx, conn, "BootNotification", req, &response); err != nil {
			return err
		}
		c.mu.Lock()
		c.bootStatus, c.bootRetryAt = response.Status, ""
		if response.Status == "Accepted" {
			if c.bootReason == reason {
				c.bootReason = ""
			}
			if reason == firmwareBootReason {
				c.firmwareBooted(time.Now())
			}
			c.heartbeat = secondsOr(response.Interval, c.heartbeat)
			if response.Interval > 0 {
				c.values["heartbeatInterval"] = fmt.Sprint(int(c.heartbeat / time.Second))
			}
			c.mu.Unlock()
			return nil
		}
		wait := secondsOr(response.Interval, 30*time.Second)
		known := response.Status == "Rejected" || response.Status == "Pending"
		if known {
			c.bootRetryAt = time.Now().Add(wait).UTC().Format(time.RFC3339)
		}
		c.mu.Unlock()
		if !known {
			return fmt.Errorf("unknown boot status %q", response.Status)
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return context.Cause(ctx)
		case <-c.triggerBoot:
			timer.Stop()
			if reason != firmwareBootReason {
				req.Reason = "Triggered"
			}
		case <-timer.C:
		}
	}
}

// bootMessage reads the installed version with c.mu held.
func (c *Charger) bootMessage(reason string) bootRequest {
	m := c.cfg.Model
	return bootRequest{Reason: reason, ChargingStation: stationIdentity{
		VendorName: m.Vendor, Model: m.Name, FirmwareVersion: c.sim.FirmwareVersion(m.Firmware),
	}}
}

func secondsOr(seconds int, fallback time.Duration) time.Duration {
	if seconds <= 0 || int64(seconds) > int64((1<<63-1)/time.Second) {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func (c *Charger) heartbeatInterval() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.heartbeat
}

func (c *Charger) call(ctx context.Context, conn *ocppj.Conn, action string, req, resp any) error {
	callCtx, cancel := context.WithTimeout(ctx, c.cfg.Timing.CallTimeout)
	defer cancel()
	err := conn.Call(callCtx, action, req, resp)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return err
}

func (c *Charger) frame(dir ocppj.Direction, frame []byte) {
	kind := core.MessageReceived
	if dir == ocppj.Sent {
		kind = core.MessageSent
		c.sent.Add(1)
	} else {
		c.received.Add(1)
	}
	if c.cfg.Log != nil {
		c.cfg.Log(core.Entry{Time: time.Now(), ChargePointID: c.ID(), Kind: kind, Text: string(frame)})
	}
}

func (c *Charger) event(format string, args ...any) {
	if c.cfg.Log != nil {
		c.cfg.Log(core.Entry{Time: time.Now(), ChargePointID: c.ID(), Kind: core.Event, Text: fmt.Sprintf(format, args...)})
	}
}
