package webui

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeSignIn struct {
	on  bool
	err error
}

func (f *fakeSignIn) Registered() (bool, error) { return f.on, f.err }
func (f *fakeSignIn) Set(on bool) error         { f.on = on; return f.err }

func TestSignInIsReadFromTheSystem(t *testing.T) {
	system := &fakeSignIn{}
	handler := Management(&Preferences{SignIn: system})
	ask := func(method, path, body string, status int, want string) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != status || (want != "" && strings.TrimSpace(w.Body.String()) != want) {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	ask("GET", "/_ui/app", "", 200, `{"signIn":false}`)
	ask("PUT", "/_ui/app/sign-in", "true", 200, `{"signIn":true}`)
	if !system.on {
		t.Fatal("the system was not told")
	}
	system.on = false // Turned off in the system's settings.
	ask("GET", "/_ui/app", "", 200, `{"signIn":false}`)
	ask("PUT", "/_ui/app/sign-in", `"yes"`, 400, "")
	system.err = errors.New("denied")
	ask("GET", "/_ui/app", "", 500, "")
	ask("PUT", "/_ui/app/sign-in", "true", 500, "")

	handler = Management(&Preferences{})
	ask("GET", "/_ui/app", "", 200, `{}`)
	ask("PUT", "/_ui/app/sign-in", "true", 404, "")
}

func TestQuitAnswersBeforeItStops(t *testing.T) {
	stopped := make(chan struct{})
	w := httptest.NewRecorder()
	Management(&Preferences{Quit: func() { close(stopped) }}).ServeHTTP(w, httptest.NewRequest("POST", "/_ui/app/quit", nil))
	if w.Code != http.StatusAccepted {
		t.Fatal(w.Code)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the Web UI was not stopped")
	}
}

func TestLaunchFileOpensAPage(t *testing.T) {
	s := NewServer("127.0.0.1:1", nil)
	defer s.Close()
	if _, err := s.LaunchFile("preferences"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LaunchFile("//example.com"); err == nil {
		t.Fatal("only pages of the Web UI can be opened")
	}
}
