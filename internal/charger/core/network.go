package core

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"
)

var (
	ErrReboot  = errors.New("the charger is rebooting")
	ErrNetwork = errors.New("the network connection was taken down")
	ErrOff     = errors.New("the charger is stopped")
)

// RunConnections keeps the physical network up while the charger has power.
// The adapter supplies one connection, including its boot and wire traffic.
func (s *Simulation) RunConnections(ctx context.Context, mu *sync.Mutex, timing Timing, session func(context.Context) (bool, error), event func(string, ...any)) {
	wait := timing.ReconnectMin
	setOffline := func() {
		mu.Lock()
		s.Connection = Offline
		mu.Unlock()
	}
	for s.waitForNetwork(ctx, mu) {
		connected, err := session(ctx)
		if ctx.Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrReboot):
			setOffline()
			event("rebooting")
			if !sleep(ctx, timing.Reboot) {
				return
			}
			event("powered on again")
			wait = timing.ReconnectMin
			continue
		case errors.Is(err, ErrNetwork):
			wait = timing.ReconnectMin
			continue
		}
		if connected {
			event("connection lost: %v", err)
			wait = timing.ReconnectMin
		} else {
			event("could not connect: %v", err)
		}
		setOffline()
		// Stagger retries so a site does not reconnect all at once.
		pause := wait + time.Duration(rand.Int64N(int64(wait)/4+1))
		event("retrying in %s", pause.Round(time.Millisecond))
		if !sleep(ctx, pause) {
			return
		}
		wait = min(wait*2, timing.ReconnectMax)
	}
}

// Wait or wake on this channel when an action changes network availability.
func (s *Simulation) NetworkChanged() <-chan struct{} { return s.networkChanged }

func (s *Simulation) waitForNetwork(ctx context.Context, mu *sync.Mutex) bool {
	for {
		mu.Lock()
		down := s.NetworkDown
		if down {
			s.Connection = Offline
		}
		mu.Unlock()
		if !down {
			return true
		}
		select {
		case <-s.networkChanged:
		case <-ctx.Done():
			return false
		}
	}
}

func (s *Simulation) TakeOffline(mu *sync.Mutex, duration time.Duration, event func(string, ...any)) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	switch {
	case s.PoweredOff():
		return "", ErrOff
	case s.NetworkDown:
		return "", errors.New("the charger is already offline")
	}
	s.NetworkDown = true
	s.signalNetwork()
	if duration <= 0 {
		event("network connection taken down")
		return "offline", nil
	}
	event("network connection taken down for %s", duration)
	s.netTimer = time.AfterFunc(duration, func() { _, _ = s.BringOnline(mu, event) })
	return fmt.Sprintf("offline for %s", duration), nil
}

func (s *Simulation) BringOnline(mu *sync.Mutex, event func(string, ...any)) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	switch {
	case s.PoweredOff():
		return "", ErrOff
	case !s.NetworkDown:
		return "", errors.New("the charger was not taken offline; when it loses the CSMS by itself, it reconnects by itself")
	}
	s.NetworkDown = false
	if s.netTimer != nil {
		s.netTimer.Stop()
		s.netTimer = nil
	}
	s.signalNetwork()
	event("network connection restored")
	return "online, connecting", nil
}

func (s *Simulation) signalNetwork() {
	select {
	case s.networkChanged <- struct{}{}:
	default:
	}
}

func sleep(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
