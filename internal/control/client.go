package control

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// probeTimeout bounds how long finding out who is behind a socket may take.
const probeTimeout = 2 * time.Second

// Client talks to one running site.
type Client struct {
	// Info describes the site behind the socket.
	Info Info
	http *http.Client
}

// Subscription follows control-channel changes for one running site.
type Subscription struct {
	Changes <-chan struct{}
	cancel  context.CancelFunc
	body    io.ReadCloser
}

// Subscribe opens a control-channel event stream for this running site. The
// site must start it as fast as it answers a probe.
func (c *Client) Subscribe(ctx context.Context) (*Subscription, error) {
	subCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(subCtx, http.MethodGet, "http://plugyard/v1/events", nil)
	if err != nil {
		cancel()
		return nil, err
	}
	late := time.AfterFunc(probeTimeout, cancel)
	response, err := c.http.Do(req)
	if err != nil {
		late.Stop()
		cancel()
		return nil, err
	}
	if !late.Stop() {
		response.Body.Close()
		return nil, context.DeadlineExceeded
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		cancel()
		return nil, fmt.Errorf("site returned %s", response.Status)
	}
	changes := make(chan struct{}, 1)
	subscription := &Subscription{Changes: changes, cancel: cancel, body: response.Body}
	go func() {
		defer close(changes)
		defer response.Body.Close()
		scanner := bufio.NewScanner(response.Body)
		event := ""
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimPrefix(line, "event: ")
			}
			if line == "" {
				if event == "changed" {
					select {
					case changes <- struct{}{}:
					default:
					}
				}
				event = ""
			}
		}
	}()
	return subscription, nil
}

// Close stops following control-channel changes.
func (s *Subscription) Close() {
	s.cancel()
	_ = s.body.Close()
}

func newHTTPClient(path string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", path)
			},
		},
	}
}

// probe asks the process behind a socket who it is.
func probe(ctx context.Context, path string) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	c := &Client{http: newHTTPClient(path)}
	if err := c.do(ctx, http.MethodGet, "/v1/info", nil, &c.Info); err != nil {
		c.http.CloseIdleConnections()
		return nil, err
	}
	return c, nil
}

// NobodyListens reports whether a probe failed because no process is behind the
// socket file. A process that is only slow to answer still needs its file: it
// cannot be reached again without it.
func NobodyListens(err error) bool {
	// Windows has its own number for a refused connection, WSAECONNREFUSED,
	// which syscall.ECONNREFUSED does not match.
	const refusedOnWindows = syscall.Errno(10061)
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, refusedOnWindows) || errors.Is(err, syscall.ENOTSOCK)
}

// VersionError identifies a site speaking a different control protocol.
type VersionError struct {
	Site     string
	Protocol int
}

func (e *VersionError) Error() string {
	return fmt.Sprintf("site %q is run by a different version of plugyard; use that version to control it", e.Site)
}

// Discover returns a client for every site running under dataDir, sorted by
// site name. Sockets left behind by processes that died are removed.
func Discover(ctx context.Context, dataDir string) ([]*Client, error) {
	paths, err := filepath.Glob(filepath.Join(dataDir, socketPrefix+"*"+socketSuffix))
	if err != nil {
		return nil, err
	}

	var clients []*Client
	defer func() {
		for _, c := range clients {
			c.Close()
		}
	}()
	for _, path := range paths {
		c, err := probe(ctx, path)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if NobodyListens(err) {
				_ = os.Remove(path)
			}
			continue
		}
		if c.Info.Protocol != ProtocolVersion {
			c.Close()
			return nil, &VersionError{Site: c.Info.Site, Protocol: c.Info.Protocol}
		}
		clients = append(clients, c)
	}
	sort.Slice(clients, func(i, j int) bool { return clients[i].Info.Site < clients[j].Info.Site })
	result := clients
	clients = nil
	return result, nil
}

// Chargers returns the state of every charger in the site.
func (c *Client) Chargers(ctx context.Context) ([]ChargerState, error) {
	var wire []wireState
	if err := c.do(ctx, http.MethodGet, "/v1/chargers", nil, &wire); err != nil {
		return nil, err
	}
	states := make([]ChargerState, len(wire))
	for i, w := range wire {
		states[i] = w.ChargerState
		states[i].Powered = w.Powered
	}
	return states, nil
}

// Inspect returns everything the site knows about one of its chargers.
func (c *Client) Inspect(ctx context.Context, chargePointID string) (Inspection, error) {
	var out Inspection
	err := c.do(ctx, http.MethodGet, "/v1/inspect?id="+url.QueryEscape(chargePointID), nil, &out)
	return out, err
}

// Power powers chargers of the site on or off, or removes them, and returns
// one result per charge point ID, in the order given.
func (c *Client) Power(ctx context.Context, req PowerRequest) ([]ExecResult, error) {
	var results []ExecResult
	err := c.do(ctx, http.MethodPost, "/v1/power", req, &results)
	return results, err
}

// Exec runs an action on chargers of the site and returns one result per
// charge point ID, in the order given.
func (c *Client) Exec(ctx context.Context, req ExecRequest) ([]ExecResult, error) {
	var results []ExecResult
	err := c.do(ctx, http.MethodPost, "/v1/exec", req, &results)
	return results, err
}

// Shutdown asks the site to shut down in an orderly way and waits until its
// process has stopped answering.
func (c *Client) Shutdown(ctx context.Context) error {
	var ignored struct{}
	if err := c.do(ctx, http.MethodPost, "/v1/shutdown", struct{}{}, &ignored); err != nil {
		return err
	}
	for {
		c.http.CloseIdleConnections()
		probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
		err := c.do(probeCtx, http.MethodGet, "/v1/info", nil, &Info{})
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return nil
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Probe returns a client for the site with the given name if it is running
// under dataDir.
func Probe(ctx context.Context, dataDir, siteName string) (*Client, error) {
	return probe(ctx, SocketPath(dataDir, siteName))
}

// ProbePath returns a client for a running site's known control socket path.
func ProbePath(ctx context.Context, path string) (*Client, error) {
	return probe(ctx, path)
}

// Close releases the client's connection.
func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) do(ctx context.Context, method, path string, body, result any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}

	// The host is a placeholder: the transport always dials the socket.
	req, err := http.NewRequestWithContext(ctx, method, "http://plugyard"+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("the site answered %s: %s", resp.Status, strings.TrimSpace(string(text)))
	}
	return json.NewDecoder(resp.Body).Decode(result)
}

// Observe reads one matching site's control channel without cleaning up a failed socket.
func Observe(ctx context.Context, path string) (Info, []ChargerState, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c, err := probe(ctx, path)
	if err != nil {
		return Info{}, nil, err
	}
	defer c.Close()
	if c.Info.Site == "" || SocketPath(filepath.Dir(path), c.Info.Site) != path {
		return Info{}, nil, fmt.Errorf("unexpected site identity")
	}
	if c.Info.Protocol != ProtocolVersion {
		return c.Info, nil, &VersionError{Site: c.Info.Site, Protocol: c.Info.Protocol}
	}
	rows, err := c.Chargers(ctx)
	if err == nil && len(rows) != c.Info.Chargers {
		err = fmt.Errorf("incomplete inventory")
	}
	return c.Info, rows, err
}
