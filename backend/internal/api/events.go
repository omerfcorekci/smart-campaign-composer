package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
)

// eventStream writes Server-Sent Events. The headers go out with the first
// event, so a request that fails earlier can still get a normal error status.
type eventStream struct {
	w       http.ResponseWriter
	started bool
}

func (s *eventStream) send(event string, data any) {
	if !s.started {
		s.w.Header().Set("Content-Type", "text/event-stream")
		s.w.Header().Set("Cache-Control", "no-cache")
		s.started = true
	}
	// JSON never contains a raw line break, so one data line is enough.
	encoded, err := json.Marshal(data)
	if err != nil {
		slog.Error("encode event", "event", event, "error", err)
		return
	}
	// A write only fails when the browser is gone, and that also cancels the
	// request context.
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, encoded)
	_ = http.NewResponseController(s.w).Flush()
}

// keepAlive writes a comment, which browsers ignore. It keeps proxies from
// closing a quiet stream.
func (s *eventStream) keepAlive() {
	fmt.Fprint(s.w, ":\n\n")
	_ = http.NewResponseController(s.w).Flush()
}
