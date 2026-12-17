// Package lifecycle tracks whether the API is shutting down and how many HTTP
// requests are still in flight, so health checks can report draining and
// shutdown can log what it is waiting for (#526).
package lifecycle

import (
	"sync/atomic"

	"github.com/gin-gonic/gin"
)

var (
	shuttingDown atomic.Bool
	inFlight     atomic.Int64
)

// BeginShutdown marks the process as draining. Readiness checks report
// unavailable from this point, so load balancers stop sending new traffic.
func BeginShutdown() {
	shuttingDown.Store(true)
}

// IsShuttingDown reports whether BeginShutdown has been called.
func IsShuttingDown() bool {
	return shuttingDown.Load()
}

// InFlight returns the number of HTTP requests currently being handled.
func InFlight() int64 {
	return inFlight.Load()
}

// Middleware counts requests in flight. Register it before any other
// middleware so the count covers the full request.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		inFlight.Add(1)
		defer inFlight.Add(-1)
		c.Next()
	}
}
