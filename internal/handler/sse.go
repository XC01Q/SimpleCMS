package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/security"
)

// SSEHandler streams live telemetry and admin log events via Server-Sent Events.
type SSEHandler struct {
	settings domain.SettingsRepository
	bus      *eventbus.Bus
	metrics  *metrics.Collector
	sseLimit *security.SSELimiter
}

// NewSSEHandler creates an SSEHandler.
func NewSSEHandler(settings domain.SettingsRepository, bus *eventbus.Bus, collector *metrics.Collector) *SSEHandler {
	return &SSEHandler{
		settings: settings,
		bus:      bus,
		metrics:  collector,
		sseLimit: security.NewSSELimiter(5, 200),
	}
}

// HandlePublicMetrics streams live telemetry JSON on GET /api/sse/metrics.
func (h *SSEHandler) HandlePublicMetrics(w http.ResponseWriter, r *http.Request) {
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	if !sc.FeatureTelemetry {
		http.NotFound(w, r)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}
	release, ok := h.sseLimit.Acquire(auth.ClientIP(r))
	if !ok {
		http.Error(w, "Too many active streams", http.StatusTooManyRequests)
		return
	}
	defer release()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// Send immediate initial telemetry frame
	if h.metrics != nil {
		snap := h.metrics.Snapshot(r.Context())
		if b, err := json.Marshal(snap); err == nil {
			_, _ = fmt.Fprintf(w, "event: telemetry\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}

	ch, unsub := h.bus.Subscribe("metrics", 16)
	defer unsub()

	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			b, err := json.Marshal(ev.Payload)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: telemetry\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}
