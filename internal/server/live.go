package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/apv022/noisemachine/internal/core"
	"github.com/gorilla/websocket"
)

// handleLive is behind api(false) for the same Host, Origin and token checks
// as the event stream. Only transient, validated performance gestures are
// accepted here. Project edits still go through the HTTP command endpoint.
func (sv *Server) handleLive(w http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{HandshakeTimeout: 3 * time.Second, CheckOrigin: sv.originOK}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(4096)
	stopped := make(chan struct{})
	defer close(stopped)
	replies := make(chan *core.Response, 8)
	go func() {
		defer close(replies)
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.TextMessage {
				return
			}
			var req core.Request
			if json.Unmarshal(data, &req) != nil || (req.Command != "live.note" && req.Command != "live.control") {
				return
			}
			resp := sv.E.Exec(r.Context(), core.Request{Command: req.Command, Args: req.Args})
			select {
			case replies <- resp:
			case <-stopped:
				return
			}
		}
	}()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		var msg any
		select {
		case <-sv.liveDone:
			return
		case reply, ok := <-replies:
			if !ok {
				return
			}
			msg = reply
		case <-tick.C:
			msg = sv.live.Status()
		}
		conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if conn.WriteJSON(msg) != nil {
			return
		}
	}
}
