package ocpp201

import (
	"crypto/tls"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
)

type securityEvent struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
}

func (c *Charger) recordConnectionFailure(err error) {
	var cert *tls.CertificateVerificationError
	var alert tls.AlertError
	var handshake *ocppj.HandshakeError
	var kind string
	switch {
	case errors.As(err, &cert):
		kind = "InvalidCsmsCertificate"
	case (errors.As(err, &alert) && alert == 70) || strings.Contains(err.Error(), "tls: protocol version not supported"):
		kind = "InvalidTLSVersion"
	case errors.As(err, &handshake) && (handshake.StatusCode == http.StatusUnauthorized || handshake.StatusCode == http.StatusForbidden):
		c.event("security: FailedToAuthenticateAtCsms")
		return
	default:
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, call := range c.queue {
		if event, ok := call.Body.(*securityEvent); ok && event.Type == kind {
			return
		}
	}
	now := time.Now()
	c.event("security: %s", kind)
	c.queueCall("SecurityEventNotification", &securityEvent{Type: kind, Timestamp: now.UTC()})
	c.save(now)
}
