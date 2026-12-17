package workers

import (
	"context"
	"sync"
	"time"

	"github.com/Gpay-Remit/gpay-remit/logger"
)

// monitorInterval is the heartbeat cadence of the monitor worker. It has no
// work of its own; the heartbeat lets the health endpoint see that it is alive.
const monitorInterval = 30 * time.Second

func StartMonitor(ctx context.Context, wg *sync.WaitGroup) {
	Register("monitor", monitorInterval)

	wg.Add(1)
	go func() {
		defer wg.Done()
		logger.Log.Info("Monitor worker started")

		ticker := time.NewTicker(monitorInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				logger.Log.Info("Monitor worker stopped")
				return
			case <-ticker.C:
				RecordRun("monitor", nil)
			}
		}
	}()
}
