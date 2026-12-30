// Package uilifecycle coordinates a foreground UI server with later CLI
// invocations. Its control socket is private to the user's data directory,
// independent of the HTTP listener and the sites' control sockets.
package uilifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"time"

	"github.com/Amraa1/plugyard/internal/preferences"
)

// Browser owns one UI listener's sessions. Each launch gets a fresh entry point.
type Browser interface {
	http.Handler
	URL() string
	// LaunchFile opens the page with this path, such as "preferences".
	LaunchFile(page string) (string, error)
	Close()
}

// Host is what a new Browser is given by the server that carries it.
type Host struct {
	Addr string
	Port int
	// PreferredPort is the port the search started from. It differs from
	// Port when that one was unavailable.
	PreferredPort int
	Preferences   *preferences.Store
	// Quit stops the server, as Stop does. It does not wait.
	Quit func()
}

// Launch is returned by Open. Only the process hosting the UI waits on Done.
type Launch struct {
	URL, File string
	Done      <-chan error
}

// portTries is how many ports after the preferred one are tried.
const portTries = 20

// Open starts the server or reopens the existing one. A zero port requests
// the preferred port or the next available one. Cancelling the owner's context stops only the UI.
func Open(ctx context.Context, dir string, port int, newBrowser func(Host) Browser) (Launch, error) {
	return run(ctx, dir, request{Action: "open", Port: port}, newBrowser)
}

// Reopen opens a page of the running server. It starts none: the URL is empty
// if the server isn't running.
func Reopen(ctx context.Context, dir string, port int, page string) (Launch, error) {
	return run(ctx, dir, request{Action: "open", Port: port, Page: page}, nil)
}

// OutputPath is the file for what a background server prints, which is only
// what goes wrong with it. Its folder is private to this user.
func OutputPath(dir string) (string, error) {
	home, err := homeOf(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "out.log"), makePrivate(home)
}

func homeOf(dir string) (string, error) {
	who, err := user.Current()
	if err != nil {
		return "", err
	}
	uid := sha256.Sum256([]byte(who.Uid))
	return filepath.Join(dir, fmt.Sprintf("ui-%x", uid[:6])), nil
}

// Status reports the URL or an empty string if the server isn't running.
func Status(ctx context.Context, dir string) (string, error) {
	result, err := run(ctx, dir, request{Action: "status"}, nil)
	return result.URL, err
}

// Stop waits for the listener to close and returns its former URL, if any.
func Stop(ctx context.Context, dir string) (string, error) {
	result, err := run(ctx, dir, request{Action: "stop"}, nil)
	return result.URL, err
}

type request struct {
	Action string
	Port   int
	Page   string `json:",omitempty"`
}
type response struct {
	URL, File, Error string
}

func run(ctx context.Context, dir string, req request, newBrowser func(Host) Browser) (Launch, error) {
	home, err := homeOf(dir)
	if err != nil {
		return Launch{}, err
	}
	if newBrowser != nil {
		if err := makePrivate(home); err != nil {
			return Launch{}, err
		}
	}
	info, err := os.Lstat(home)
	if errors.Is(err, os.ErrNotExist) {
		return Launch{}, nil
	}
	if err != nil {
		return Launch{}, err
	}
	if !info.IsDir() || !private(home, info) {
		return Launch{}, fmt.Errorf("Web UI control directory %s must be private to this user", home)
	}
	path := filepath.Join(home, "ctl")
	if len(path) > 103 {
		return Launch{}, fmt.Errorf("Web UI control socket path is too long (%d bytes, limit 103). Set PLUGYARD_DATA_DIR to a shorter path", len(path))
	}

	// The lock belongs to the process, so a crash releases it even if the
	// socket remains. Only its holder may remove a stale socket or bind a port.
	lock, err := os.OpenFile(filepath.Join(home, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return Launch{}, err
	}
	defer func() {
		if lock != nil {
			lock.Close()
		}
	}()
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for {
		own, err := tryLock(lock)
		if err != nil {
			return Launch{}, err
		}
		if own {
			if newBrowser == nil {
				return Launch{}, nil
			}
			launch, err := start(ctx, home, path, lock, req.Port, newBrowser)
			if err == nil {
				lock = nil // The server keeps the lock until shutdown.
			}
			return launch, err
		}
		// A simultaneous launch may be between acquiring the lock and listen.
		conn, err := (&net.Dialer{}).DialContext(wait, "unix", path)
		if err == nil {
			defer conn.Close()
			deadline, _ := wait.Deadline()
			conn.SetDeadline(deadline)
			if err := json.NewEncoder(conn).Encode(req); err != nil {
				return Launch{}, err
			}
			var reply response
			if err := json.NewDecoder(io.LimitReader(conn, 16384)).Decode(&reply); err != nil {
				return Launch{}, fmt.Errorf("cannot reach the running Web UI: %w", err)
			}
			if reply.Error != "" {
				return Launch{}, errors.New(reply.Error)
			}
			return Launch{URL: reply.URL, File: reply.File}, nil
		}
		select {
		case <-wait.Done():
			return Launch{}, fmt.Errorf("cannot reach the running Web UI: %w", err)
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func start(ctx context.Context, home, path string, lock *os.File, port int, newBrowser func(Host) Browser) (Launch, error) {
	saved := preferences.Open(home)
	preferred, tries := port, 0
	if port == 0 {
		// An unreadable file yields defaults, and the browser reports it.
		reading, _ := saved.Read()
		preferred, tries = reading.Values.Port, portTries
	}
	listener, err := listen(preferred, tries)
	if err != nil {
		return Launch{}, err
	}
	ctx, quit := context.WithCancel(ctx)
	browser := newBrowser(Host{
		Addr: listener.Addr().String(), Port: listener.Addr().(*net.TCPAddr).Port,
		PreferredPort: preferred, Preferences: saved, Quit: quit,
	})
	file, err := browser.LaunchFile("")
	if err != nil {
		quit()
		listener.Close()
		browser.Close()
		return Launch{}, err
	}
	ctl, err := listenControl(path)
	if err != nil {
		quit()
		listener.Close()
		browser.Close()
		return Launch{}, err
	}
	done := make(chan error, 1)
	launch := Launch{URL: browser.URL(), File: file, Done: done}
	go func() {
		defer quit()
		done <- serve(ctx, listener, ctl, lock, browser)
	}()
	return launch, nil
}

// listen takes the preferred port or one of the tries after it, skipping those
// in use or reserved by the system.
func listen(preferred, tries int) (net.Listener, error) {
	last := min(preferred+tries, 65535)
	for port := preferred; ; port++ {
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		listener, err := net.Listen("tcp4", addr)
		switch {
		case err == nil:
			return listener, nil
		case tries == 0 || !unavailable(err):
			return nil, fmt.Errorf("cannot start Web UI on %s: %w", addr, err)
		case port == last:
			return nil, fmt.Errorf("cannot start Web UI: ports %d to %d are all unavailable. Choose another with --port", preferred, last)
		}
	}
}

func listenControl(path string) (net.Listener, error) {
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	return net.Listen("unix", path)
}

func serve(ctx context.Context, listener, ctl net.Listener, lock *os.File, browser Browser) error {
	server := &http.Server{Handler: browser, ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			failed <- err
			ctl.Close()
		}
	}()
	// Close the listener and release the lock before acknowledging stop.
	var stopped net.Conn
	url := browser.URL()
	defer func() {
		ctl.Close()
		server.Close()
		listener.Close() // The server does not know it yet if it has only just started.
		browser.Close()
		lock.Close()
		if stopped != nil {
			json.NewEncoder(stopped).Encode(response{URL: url})
			stopped.Close()
		}
	}()
	halt := context.AfterFunc(ctx, func() { ctl.Close() })
	defer halt()
	for {
		conn, err := ctl.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			select {
			case cause := <-failed:
				return cause
			default:
				return err
			}
		}
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		var req request
		if err := json.NewDecoder(io.LimitReader(conn, 1024)).Decode(&req); err != nil {
			conn.Close()
			continue
		}
		reply := response{URL: url}
		switch req.Action {
		case "stop":
			stopped = conn
			return nil
		case "status":
		case "open":
			if req.Port != 0 && req.Port != listener.Addr().(*net.TCPAddr).Port {
				reply.Error = fmt.Sprintf("Web UI already running at %s. Run 'plugyard ui stop' before changing the port", url)
			} else {
				file, err := browser.LaunchFile(req.Page)
				if err != nil {
					reply.Error = err.Error()
				} else {
					reply.File = file
				}
			}
		default:
			reply.Error = "unknown Web UI command"
		}
		json.NewEncoder(conn).Encode(reply)
		conn.Close()
	}
}
