package webui

import (
	"crypto/rand"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

type launch struct {
	path    string
	expires time.Time
	timer   *time.Timer
}

// LaunchFile returns a file URL the CLI can open or print without putting a
// credential in process arguments or terminal output. Only the launching user
// can read the file. Fragments never reach the HTTP request line. The page is
// the path of one of the pages, and the Overview when empty.
func (s *Server) LaunchFile(page string) (string, error) {
	if !pages["/"+page] {
		return "", fmt.Errorf("the Web UI has no page %q", page)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", os.ErrClosed
	}
	dir, err := filepath.Abs(os.TempDir())
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "plugyard-"+rand.Text()+".html")
	f, err := createPrivate(path)
	if err != nil {
		return "", err
	}
	token := rand.Text()
	_, err = fmt.Fprintf(f, `<!doctype html><meta name="referrer" content="no-referrer"><meta http-equiv="refresh" content="0;url=%s"><title>Opening Plugyard</title>`, html.EscapeString(s.URL()+page+"#launch="+token))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	l := &launch{path: path, expires: time.Now().Add(launchTTL)}
	s.launches[token] = l
	l.timer = time.AfterFunc(launchTTL, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.removeLaunch(token)
	})
	filePath := filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		filePath = "/" + filePath
	}
	return (&url.URL{Scheme: "file", Path: filePath}).String(), nil
}

// Caller holds s.mu.
func (s *Server) removeLaunch(token string) {
	if l := s.launches[token]; l != nil {
		delete(s.launches, token)
		l.timer.Stop()
		_ = os.Remove(l.path)
	}
}
