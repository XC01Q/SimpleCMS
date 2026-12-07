package metrics

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
)

// SystemMetrics represents a real-time runtime and storage snapshot.
type SystemMetrics struct {
	UptimeSec        int64   `json:"uptime_sec"`
	Goroutines       int     `json:"goroutines"`
	MemAllocBytes    uint64  `json:"mem_alloc_bytes"`
	MemSysBytes      uint64  `json:"mem_sys_bytes"`
	DBSizeBytes      int64   `json:"db_size_bytes"`
	HTTPRequests     int64   `json:"http_requests"`
	AvgLatencyMS     float64 `json:"avg_latency_ms"`
	ActiveReaders    int     `json:"active_readers"`
	AnalyticsDropped int64   `json:"analytics_dropped"`
	SSESubscribers   int     `json:"sse_subscribers"`
}

// Collector gathers runtime, DB, HTTP, and analytics telemetry.
type Collector struct {
	backup    domain.BackupStore
	bus       *eventbus.Bus
	tracker   *analytics.Tracker
	startedAt time.Time

	httpRequests   atomic.Int64
	httpDurationNS atomic.Int64
}

// NewCollector creates a telemetry Collector.
func NewCollector(backup domain.BackupStore, bus *eventbus.Bus, tracker *analytics.Tracker) *Collector {
	return &Collector{
		backup:    backup,
		bus:       bus,
		tracker:   tracker,
		startedAt: time.Now().UTC(),
	}
}

// RecordHTTP records an HTTP request duration into atomic latency counters.
func (c *Collector) RecordHTTP(dur time.Duration) {
	c.httpRequests.Add(1)
	c.httpDurationNS.Add(dur.Nanoseconds())
}

// Snapshot collects the current SystemMetrics snapshot.
func (c *Collector) Snapshot(ctx context.Context) SystemMetrics {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	reqs := c.httpRequests.Load()
	totalNS := c.httpDurationNS.Load()
	var avgMS float64
	if reqs > 0 {
		avgMS = float64(totalNS) / float64(reqs) / 1e6
	}

	var dbSize int64
	if c.backup != nil {
		if sz, err := c.backup.DBSizeBytes(ctx); err == nil {
			dbSize = sz
		}
	}

	var activeReaders int
	var dropped int64
	if c.tracker != nil {
		activeReaders = c.tracker.ActiveReaders()
		dropped = c.tracker.DroppedCount()
	}

	var sseSubs int
	if c.bus != nil {
		sseSubs = c.bus.SubscriberCount("logs") + c.bus.SubscriberCount("metrics")
	}

	return SystemMetrics{
		UptimeSec:        int64(time.Since(c.startedAt).Seconds()),
		Goroutines:       runtime.NumGoroutine(),
		MemAllocBytes:    mem.Alloc,
		MemSysBytes:      mem.Sys,
		DBSizeBytes:      dbSize,
		HTTPRequests:     reqs,
		AvgLatencyMS:     avgMS,
		ActiveReaders:    activeReaders,
		AnalyticsDropped: dropped,
		SSESubscribers:   sseSubs,
	}
}

// StartPublisher periodically emits SystemMetrics onto EventBus topic "metrics".
func (c *Collector) StartPublisher(ctx context.Context, interval time.Duration) {
	if c.bus == nil {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				snap := c.Snapshot(ctx)
				c.bus.Publish(eventbus.Event{
					Topic:     "metrics",
					Type:      "telemetry",
					Timestamp: time.Now().UTC(),
					Payload:   snap,
				})
			}
		}
	}()
}

// PrometheusHandler serves Prometheus text format metrics when token is configured and matched via Bearer auth.
func (c *Collector) PrometheusHandler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(token) == "" {
			http.NotFound(w, r)
			return
		}

		authHdr := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(authHdr, prefix) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="simplecms-metrics"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		provided := strings.TrimPrefix(authHdr, prefix)
		if len(provided) != len(token) || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="simplecms-metrics"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		snap := c.Snapshot(r.Context())
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = fmt.Fprintf(w,
			"# HELP simplecms_uptime_seconds Node uptime in seconds.\n"+
				"# TYPE simplecms_uptime_seconds gauge\n"+
				"simplecms_uptime_seconds %d\n"+
				"# HELP simplecms_goroutines Number of active goroutines.\n"+
				"# TYPE simplecms_goroutines gauge\n"+
				"simplecms_goroutines %d\n"+
				"# HELP simplecms_memory_alloc_bytes Allocated heap bytes.\n"+
				"# TYPE simplecms_memory_alloc_bytes gauge\n"+
				"simplecms_memory_alloc_bytes %d\n"+
				"# HELP simplecms_memory_sys_bytes Total bytes obtained from OS.\n"+
				"# TYPE simplecms_memory_sys_bytes gauge\n"+
				"simplecms_memory_sys_bytes %d\n"+
				"# HELP simplecms_db_size_bytes SQLite database size in bytes.\n"+
				"# TYPE simplecms_db_size_bytes gauge\n"+
				"simplecms_db_size_bytes %d\n"+
				"# HELP simplecms_http_requests_total Total HTTP requests handled.\n"+
				"# TYPE simplecms_http_requests_total counter\n"+
				"simplecms_http_requests_total %d\n"+
				"# HELP simplecms_http_avg_latency_ms Average HTTP latency in milliseconds.\n"+
				"# TYPE simplecms_http_avg_latency_ms gauge\n"+
				"simplecms_http_avg_latency_ms %.3f\n"+
				"# HELP simplecms_active_readers Currently active readers (5m window).\n"+
				"# TYPE simplecms_active_readers gauge\n"+
				"simplecms_active_readers %d\n"+
				"# HELP simplecms_analytics_dropped_total Dropped analytics events on channel overflow.\n"+
				"# TYPE simplecms_analytics_dropped_total counter\n"+
				"simplecms_analytics_dropped_total %d\n",
			snap.UptimeSec,
			snap.Goroutines,
			snap.MemAllocBytes,
			snap.MemSysBytes,
			snap.DBSizeBytes,
			snap.HTTPRequests,
			snap.AvgLatencyMS,
			snap.ActiveReaders,
			snap.AnalyticsDropped,
		)
	})
}
