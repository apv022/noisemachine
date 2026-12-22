package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/apv022/noisemachine/internal/core"
	"github.com/gorilla/websocket"
)

func TestLiveSocket(t *testing.T) {
	sv, _ := start(t)
	url := "ws" + strings.TrimPrefix(sv.URL, "http") + "/api/v1/live"
	for _, bad := range []struct {
		suffix string
		header http.Header
		code   int
	}{
		{"", nil, 401},
		{"?token=" + sv.Token, http.Header{"Origin": {"https://elsewhere.invalid"}}, 403},
		{"?token=" + sv.Token, http.Header{"Host": {"elsewhere.invalid"}}, 421},
	} {
		conn, r, err := websocket.DefaultDialer.Dial(url+bad.suffix, bad.header)
		if err == nil {
			conn.Close()
			t.Fatal("accepted invalid live connection")
		}
		if r == nil || r.StatusCode != bad.code {
			t.Fatalf("expected %d, got %v", bad.code, r)
		}
		r.Body.Close()
	}
	for _, req := range []core.Request{
		{Command: "track.add", Args: map[string]any{"instrument": "keys"}},
		{Command: "audio.set", Args: map[string]any{"backend": "null"}},
	} {
		if r := sv.E.Exec(context.Background(), req); !r.OK {
			t.Fatal(r.Error)
		}
	}
	conn, _, err := websocket.DefaultDialer.Dial(url+"?token="+sv.Token, http.Header{"Origin": {sv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for _, command := range []string{
		`{"command":"live.note","args":{"track":"t1","pitch":60,"velocity":1}}`,
		`{"command":"live.control","args":{"track":"t1","target":"gain","value":-3}}`,
	} {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(command)); err != nil {
			t.Fatal(err)
		}
	}
	replies := 0
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		var msg struct {
			Command  string
			OK, Open bool
			Output   struct{ PeakL float64 }
		}
		if err = json.Unmarshal(data, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Command != "" {
			if !msg.OK {
				t.Fatal(string(data))
			}
			replies++
		}
		if replies == 2 && msg.Open && msg.Output.PeakL > 0 {
			break
		}
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"command":"track.remove","args":{"track":"t1"}}`)); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
	if sv.E.Project().Track("t1") == nil {
		t.Fatal("socket edited the project")
	}
}
