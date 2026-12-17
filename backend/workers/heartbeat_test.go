package workers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withClock fixes the package clock for one test and clears the registry.
func withClock(t *testing.T, start time.Time) *time.Time {
	t.Helper()
	current := start
	prevNow := nowFunc
	nowFunc = func() time.Time { return current }
	heartbeatMu.Lock()
	heartbeats = map[string]*heartbeat{}
	heartbeatMu.Unlock()
	t.Cleanup(func() {
		nowFunc = prevNow
		heartbeatMu.Lock()
		heartbeats = map[string]*heartbeat{}
		heartbeatMu.Unlock()
	})
	return &current
}

func statusByName(t *testing.T, statuses []WorkerStatus, name string) WorkerStatus {
	t.Helper()
	for _, s := range statuses {
		if s.Name == name {
			return s
		}
	}
	require.Failf(t, "missing worker status", "no status for %q", name)
	return WorkerStatus{}
}

func TestRecordRun_CountsRunsAndErrors(t *testing.T) {
	withClock(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	Register("webhook_retry", time.Minute)

	RecordRun("webhook_retry", nil)
	RecordRun("webhook_retry", errors.New("boom"))

	s := statusByName(t, Statuses(nowFunc()), "webhook_retry")
	assert.Equal(t, int64(2), s.Runs)
	assert.Equal(t, int64(1), s.Errors)
	assert.True(t, s.LastRunFailed, "most recent run failed")
	assert.True(t, s.Healthy)
	require.NotNil(t, s.LastRun)
}

func TestRecordRun_ClearsFailureAfterSuccess(t *testing.T) {
	withClock(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	Register("monitor", 30*time.Second)

	RecordRun("monitor", errors.New("boom"))
	RecordRun("monitor", nil)

	s := statusByName(t, Statuses(nowFunc()), "monitor")
	assert.False(t, s.LastRunFailed)
	assert.Equal(t, int64(1), s.Errors, "errors stay cumulative")
}

func TestStatuses_StalenessIsThreeIntervals(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := withClock(t, start)
	Register("payment_request_expiry", time.Hour)
	RecordRun("payment_request_expiry", nil)

	*clock = start.Add(3 * time.Hour)
	assert.True(t, statusByName(t, Statuses(*clock), "payment_request_expiry").Healthy, "exactly 3 intervals is still healthy")

	*clock = start.Add(3*time.Hour + time.Second)
	assert.False(t, statusByName(t, Statuses(*clock), "payment_request_expiry").Healthy, "past 3 intervals is stalled")
}

func TestStatuses_NeverRunWorkerStallsAfterRegistrationWindow(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := withClock(t, start)
	Register("data_retention", 24*time.Hour)

	*clock = start.Add(time.Hour)
	s := statusByName(t, Statuses(*clock), "data_retention")
	assert.True(t, s.Healthy)
	assert.Nil(t, s.LastRun)

	*clock = start.Add(73 * time.Hour)
	assert.False(t, statusByName(t, Statuses(*clock), "data_retention").Healthy)
}

func TestStatuses_SortedByName(t *testing.T) {
	withClock(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	Register("monitor", time.Minute)
	Register("data_retention", time.Hour)
	Register("webhook_retry", time.Minute)

	statuses := Statuses(nowFunc())
	require.Len(t, statuses, 3)
	assert.Equal(t, "data_retention", statuses[0].Name)
	assert.Equal(t, "monitor", statuses[1].Name)
	assert.Equal(t, "webhook_retry", statuses[2].Name)
}

func TestHealthHandler_ReportsOKWhenAllWorkersAreOnSchedule(t *testing.T) {
	gin.SetMode(gin.TestMode)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	withClock(t, start)
	Register("monitor", time.Minute)
	RecordRun("monitor", nil)

	code, body := serveHealth(t, start)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "healthy", body["status"])
}

func TestHealthHandler_Returns503WhenAWorkerStalls(t *testing.T) {
	gin.SetMode(gin.TestMode)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	withClock(t, start)
	Register("monitor", time.Minute)
	RecordRun("monitor", nil)

	code, body := serveHealth(t, start.Add(10*time.Minute))
	assert.Equal(t, http.StatusServiceUnavailable, code)
	assert.Equal(t, "degraded", body["status"])
}

func TestHealthHandler_Returns503WhenNoWorkersAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	withClock(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	code, body := serveHealth(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	assert.Equal(t, http.StatusServiceUnavailable, code)
	assert.Equal(t, "no_workers_registered", body["status"])
}

func serveHealth(t *testing.T, now time.Time) (int, map[string]interface{}) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/health/workers", nil)
	HealthHandler(func() time.Time { return now })(c)

	var body map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	return w.Code, body
}
