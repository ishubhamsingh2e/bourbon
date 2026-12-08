package observability

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
)

var defaultHistogramBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type metricEntry struct {
	method string
	path   string
	status int
	count  int64
}

// MetricsCollector records HTTP traffic metrics and exports them in Prometheus exposition format.
type MetricsCollector struct {
	mu            sync.RWMutex
	entries       map[string]*metricEntry
	totalDuration int64 // nanoseconds
	totalCount    int64
	inFlight      int64
	bucketCounts  [11]int64
}

// NewMetricsCollector constructs a Prometheus MetricsCollector.
func NewMetricsCollector() *MetricsCollector {
	return &MetricsCollector{
		entries: make(map[string]*metricEntry),
	}
}

// Record increments request metrics.
func (m *MetricsCollector) Record(method, path string, status int, duration time.Duration) {
	atomic.AddInt64(&m.totalDuration, int64(duration))
	atomic.AddInt64(&m.totalCount, 1)

	sec := duration.Seconds()
	for i, bound := range defaultHistogramBuckets {
		if sec <= bound {
			atomic.AddInt64(&m.bucketCounts[i], 1)
		}
	}

	key := fmt.Sprintf("%s:%s:%d", method, path, status)

	m.mu.Lock()
	entry, exists := m.entries[key]
	if !exists {
		entry = &metricEntry{
			method: method,
			path:   path,
			status: status,
		}
		m.entries[key] = entry
	}
	m.mu.Unlock()

	atomic.AddInt64(&entry.count, 1)
}

func resolveStatus(c *core.Context, err error) int {
	status := c.StatusCode()
	if err != nil {
		var httpErr *core.Error
		if errors.As(err, &httpErr) && httpErr.Status > 0 {
			return httpErr.Status
		}
		var prob *core.ProblemDetail
		if errors.As(err, &prob) && prob.Status > 0 {
			return prob.Status
		}
		if status == 0 || status < 400 {
			return http.StatusInternalServerError
		}
	}
	if status == 0 {
		return http.StatusOK
	}
	return status
}

func escapePromLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return v
}

// Middleware automatically records response timing and status codes for Bourbon apps.
func (m *MetricsCollector) Middleware() core.MiddlewareFunc[core.HandlerFunc] {
	return func(next core.HandlerFunc) core.HandlerFunc {
		return func(c *core.Context) error {
			atomic.AddInt64(&m.inFlight, 1)
			defer atomic.AddInt64(&m.inFlight, -1)

			start := time.Now()
			err := next(c)
			duration := time.Since(start)

			route := c.RoutePattern()
			if route == "" {
				route = "_unmatched"
			}
			m.Record(c.Method(), route, resolveStatus(c, err), duration)
			return err
		}
	}
}

// ServeHTTP exports metrics in Prometheus text format (implements http.Handler).
func (m *MetricsCollector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer

	buf.WriteString("# HELP bourbon_http_requests_total Total number of HTTP requests\n")
	buf.WriteString("# TYPE bourbon_http_requests_total counter\n")

	m.mu.RLock()
	for _, e := range m.entries {
		buf.WriteString(fmt.Sprintf(
			`bourbon_http_requests_total{method="%s",path="%s",status="%d"} %d`+"\n",
			escapePromLabel(e.method), escapePromLabel(e.path), e.status, atomic.LoadInt64(&e.count),
		))
	}
	m.mu.RUnlock()

	buf.WriteString("# HELP bourbon_http_requests_in_flight Current number of in-flight HTTP requests\n")
	buf.WriteString("# TYPE bourbon_http_requests_in_flight gauge\n")
	buf.WriteString(fmt.Sprintf("bourbon_http_requests_in_flight %d\n", atomic.LoadInt64(&m.inFlight)))

	durationSec := float64(atomic.LoadInt64(&m.totalDuration)) / float64(time.Second)
	totalCount := atomic.LoadInt64(&m.totalCount)
	buf.WriteString("# HELP bourbon_http_request_duration_seconds HTTP request latency in seconds\n")
	buf.WriteString("# TYPE bourbon_http_request_duration_seconds histogram\n")
	for i, bound := range defaultHistogramBuckets {
		buf.WriteString(fmt.Sprintf(`bourbon_http_request_duration_seconds_bucket{le="%g"} %d`+"\n", bound, atomic.LoadInt64(&m.bucketCounts[i])))
	}
	buf.WriteString(fmt.Sprintf(`bourbon_http_request_duration_seconds_bucket{le="+Inf"} %d`+"\n", totalCount))
	buf.WriteString(fmt.Sprintf("bourbon_http_request_duration_seconds_sum %f\n", durationSec))
	buf.WriteString(fmt.Sprintf("bourbon_http_request_duration_seconds_count %d\n", totalCount))

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
