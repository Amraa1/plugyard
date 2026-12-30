package webui

import (
	"crypto/rand"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	launchTTL  = 2 * time.Minute
	sessionTTL = 12 * time.Hour
)

// Server keeps all authority local to a single UI process. Static assets are
// public, but every management request must carry a tab's bearer credential.
type Server struct {
	addr               string
	static, management http.Handler

	mu       sync.Mutex
	launches map[string]*launch
	sessions map[string]time.Time
	closed   bool
}

// NewServer expects the actual loopback listener address including its port.
// The management handler receives the full /_ui/... path after authentication.
func NewServer(addr string, management http.Handler) *Server {
	if management == nil {
		management = http.NotFoundHandler()
	}
	return &Server{
		addr: addr, static: Handler(), management: management,
		launches: make(map[string]*launch), sessions: make(map[string]time.Time),
	}
}

// URL is safe for status output. Knowing it grants no authority.
func (s *Server) URL() string { return "http://" + s.addr + "/" }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	origins := r.Header.Values("Origin")
	if r.Host != s.addr || len(origins) > 1 || (len(origins) == 1 && origins[0] != "http://"+s.addr) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/_ui/") {
		s.static.ServeHTTP(w, r)
		return
	}

	// Browsers may omit Origin on reads. Mutations always need an exact
	// origin plus a non-ambient credential. Never grant CORS preflights.
	if site := r.Header.Values("Sec-Fetch-Site"); len(site) > 1 || (len(site) == 1 && site[0] != "same-origin") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		if len(origins) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	auth := r.Header.Values("Authorization")
	if len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	token := strings.TrimPrefix(auth[0], "Bearer ")
	r.Header.Del("Authorization")
	if r.URL.Path == "/_ui/session" && r.Method == http.MethodPost {
		session := s.exchange(token)
		if session == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(session))
		return
	}
	s.mu.Lock()
	valid := time.Now().Before(s.sessions[token])
	s.mu.Unlock()
	if !valid {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/_ui/session" {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.management.ServeHTTP(w, r)
}

func (s *Server) exchange(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.launches[token]
	if l == nil {
		return ""
	}
	s.removeLaunch(token)
	now := time.Now()
	if !now.Before(l.expires) {
		return ""
	}
	for key, expiry := range s.sessions {
		if !now.Before(expiry) {
			delete(s.sessions, key)
		}
	}
	session := rand.Text()
	s.sessions[session] = now.Add(sessionTTL)
	return session
}

// Close invalidates all tabs and removes unused launch files.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	clear(s.sessions)
	for token := range s.launches {
		s.removeLaunch(token)
	}
	if closer, ok := s.management.(interface{ Close() }); ok {
		closer.Close()
	}
}
