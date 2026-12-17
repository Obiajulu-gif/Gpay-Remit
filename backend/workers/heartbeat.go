package workers

import (
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/Gpay-Remit/gpay-remit/metrics"
	"github.com/gin-gonic/gin"
)

// staleAfterIntervals is how many missed cycles make a worker unhealthy. A
// worker that has not completed a cycle within this many intervals of its last
// run (or of registration, before its first run) is reported as stalled (#528).
const staleAfterIntervals = 3

type heartbeat struct {
	interval     time.Duration
	registeredAt time.Time
	lastRun      time.Time
	lastFailed   bool
	runs         int64
	errs         int64
}

var (
	heartbeatMu sync.Mutex
	heartbeats  = map[string]*heartbeat{}
	// nowFunc is swapped in tests to control time.
	nowFunc = time.Now
)

// Register declares a background worker and its expected cycle interval. Call
// it when the worker starts so the health endpoint knows to expect it.
func Register(name string, interval time.Duration) {
	heartbeatMu.Lock()
	defer heartbeatMu.Unlock()
	heartbeats[name] = &heartbeat{interval: interval, registeredAt: nowFunc()}
}

// RecordRun records one completed cycle of a worker. A non-nil err counts as an
// error. Both the Prometheus metrics and the health registry are updated.
func RecordRun(name string, err error) {
	now := nowFunc()

	metrics.WorkerRunsTotal.WithLabelValues(name).Inc()
	metrics.WorkerLastRunTimestamp.WithLabelValues(name).Set(float64(now.Unix()))
	if err != nil {
		metrics.WorkerErrorsTotal.WithLabelValues(name).Inc()
	}

	heartbeatMu.Lock()
	defer heartbeatMu.Unlock()
	hb, ok := heartbeats[name]
	if !ok {
		hb = &heartbeat{registeredAt: now}
		heartbeats[name] = hb
	}
	hb.lastRun = now
	hb.runs++
	hb.lastFailed = err != nil
	if err != nil {
		hb.errs++
	}
}

// WorkerStatus is the health view of one worker. The last error message is
// deliberately omitted so the public health endpoint does not leak internals.
type WorkerStatus struct {
	Name          string     `json:"name"`
	Healthy       bool       `json:"healthy"`
	LastRun       *time.Time `json:"last_run,omitempty"`
	LastRunFailed bool       `json:"last_run_failed"`
	Runs          int64      `json:"runs"`
	Errors        int64      `json:"errors"`
}

// Statuses returns the health of every registered worker, sorted by name, as
// of now.
func Statuses(now time.Time) []WorkerStatus {
	heartbeatMu.Lock()
	defer heartbeatMu.Unlock()

	names := make([]string, 0, len(heartbeats))
	for name := range heartbeats {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]WorkerStatus, 0, len(names))
	for _, name := range names {
		hb := heartbeats[name]
		base := hb.registeredAt
		status := WorkerStatus{Name: name, LastRunFailed: hb.lastFailed, Runs: hb.runs, Errors: hb.errs}
		if !hb.lastRun.IsZero() {
			base = hb.lastRun
			last := hb.lastRun
			status.LastRun = &last
		}
		status.Healthy = hb.interval <= 0 || now.Sub(base) <= staleAfterIntervals*hb.interval
		out = append(out, status)
	}
	return out
}

// HealthHandler reports 200 when every registered worker is running on
// schedule, and 503 when any is stalled or when none are registered.
func HealthHandler(now func() time.Time) gin.HandlerFunc {
	return func(c *gin.Context) {
		statuses := Statuses(now())
		status := "healthy"
		code := http.StatusOK
		if len(statuses) == 0 {
			status = "no_workers_registered"
			code = http.StatusServiceUnavailable
		}
		for _, s := range statuses {
			if !s.Healthy {
				status = "degraded"
				code = http.StatusServiceUnavailable
				break
			}
		}
		c.JSON(code, gin.H{"status": status, "workers": statuses})
	}
}
