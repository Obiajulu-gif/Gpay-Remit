package workers

import (
	"context"
	"sync"
	"time"

	"github.com/Gpay-Remit/gpay-remit/logger"
	"github.com/Gpay-Remit/gpay-remit/services"
	"gorm.io/gorm"
)

// webhookRetryInterval is how often the worker looks for due retries. It must
// be well below the shortest backoff step (models.WebhookRetryBackoff[0] = 1m),
// otherwise that step would effectively be stretched to the poll interval.
const webhookRetryInterval = 1 * time.Minute

// StartWebhookRetryWorker periodically retries failed/pending webhook
// deliveries so they are not stuck forever after a transient failure.
func StartWebhookRetryWorker(ctx context.Context, wg *sync.WaitGroup, db *gorm.DB) {
	deliveryService := services.NewWebhookDeliveryService(db)
	Register("webhook_retry", webhookRetryInterval)

	wg.Add(1)
	go func() {
		defer wg.Done()
		logger.Log.WithField("interval", webhookRetryInterval.String()).Info("Webhook retry worker started")

		ticker := time.NewTicker(webhookRetryInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				logger.Log.Info("Webhook retry worker stopped")
				return
			case <-ticker.C:
				RecordRun("webhook_retry", runWebhookRetryCycle(deliveryService))
			}
		}
	}()
}

func runWebhookRetryCycle(deliveryService *services.WebhookDeliveryService) error {
	if err := deliveryService.RetryFailedDeliveries(); err != nil {
		logger.Log.WithField("error", err).Error("Webhook retry cycle failed")
		return err
	}

	successCount, failureCount := services.WebhookDeliveryMetrics()
	logger.Log.WithField("cumulative_success", successCount).
		WithField("cumulative_failure", failureCount).
		Info("Webhook retry cycle completed")
	return nil
}
