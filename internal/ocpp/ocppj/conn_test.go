package ocppj

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A fast answer must not reach the log before the call that it answers, or
// readers of the log cannot match them.
func TestAnswerIsReportedAfterItsCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		<-NewConn(ws, Options{Handler: func(context.Context, string, json.RawMessage) (any, *CallError) {
			return nil, nil
		}}).Done()
	}))
	defer server.Close()

	var mu sync.Mutex
	var frames []Direction
	conn, err := Dial(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http"), DialOptions{Options: Options{
		OnFrame: func(dir Direction, _ []byte) {
			if dir == Sent {
				time.Sleep(50 * time.Millisecond) // Leaves the answer time to arrive.
			}
			mu.Lock()
			defer mu.Unlock()
			frames = append(frames, dir)
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Call(t.Context(), "Heartbeat", nil, nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []Direction{Sent, Received}; !slices.Equal(frames, want) {
		t.Errorf("frames reported as %v, want %v", frames, want)
	}
}
