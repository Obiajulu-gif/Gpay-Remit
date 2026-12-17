package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestConfig_Validate_RedisDBRange(t *testing.T) {
	for _, db := range []int{0, 15} {
		cfg := validTestConfig()
		cfg.RedisDB = db
		assert.NoError(t, cfg.Validate(), "REDIS_DB=%d should be valid", db)
	}
	for _, db := range []int{-1, 16, 255} {
		cfg := validTestConfig()
		cfg.RedisDB = db
		err := cfg.Validate()
		if assert.Error(t, err, "REDIS_DB=%d should be rejected", db) {
			assert.Contains(t, err.Error(), "REDIS_DB must be between 0 and 15")
		}
	}
}

func TestConfig_Validate_MaxBatchSizeMustBePositive(t *testing.T) {
	cfg := validTestConfig()
	cfg.MaxBatchSize = 0
	err := cfg.Validate()
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "MAX_BATCH_SIZE must be greater than 0")
	}
}

func TestConfig_Validate_2FAThresholdNonNegative(t *testing.T) {
	cfg := validTestConfig()
	cfg.Requires2FAThreshold = -1
	err := cfg.Validate()
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "REQUIRES_2FA_THRESHOLD must be non-negative")
	}
}

func TestConfig_Validate_ExchangeRateCacheTTLNonNegative(t *testing.T) {
	cfg := validTestConfig()
	cfg.ExchangeRateCacheTTL = -time.Second
	err := cfg.Validate()
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "EXCHANGE_RATE_CACHE_TTL must be non-negative")
	}
}

func TestConfig_Validate_RecurringWorkerSettingsOnlyCheckedWhenEnabled(t *testing.T) {
	cfg := validTestConfig()
	cfg.RecurringWorkerEnabled = false
	cfg.RecurringWorkerInterval = 0
	cfg.RecurringWorkerBatchSize = 0
	cfg.RecurringWorkerTimeout = 0
	cfg.RecurringMaxFailures = 0
	assert.NoError(t, cfg.Validate())
}

func TestConfig_Validate_RecurringWorkerSettingsRequiredWhenEnabled(t *testing.T) {
	cfg := validTestConfig()
	cfg.RecurringWorkerEnabled = true
	cfg.RecurringWorkerInterval = 0
	cfg.RecurringWorkerBatchSize = 0
	cfg.RecurringWorkerTimeout = 0
	cfg.RecurringMaxFailures = 0

	err := cfg.Validate()
	if assert.Error(t, err) {
		for _, want := range []string{
			"RECURRING_WORKER_INTERVAL must be positive",
			"RECURRING_WORKER_BATCH_SIZE must be greater than 0",
			"RECURRING_WORKER_TIMEOUT must be positive",
			"RECURRING_MAX_FAILURES must be greater than 0",
		} {
			assert.Contains(t, err.Error(), want)
		}
	}
}

func TestConfig_Validate_RecurringWorkerValidWhenEnabled(t *testing.T) {
	cfg := validTestConfig()
	cfg.RecurringWorkerEnabled = true
	cfg.RecurringWorkerInterval = time.Minute
	cfg.RecurringWorkerBatchSize = 50
	cfg.RecurringWorkerTimeout = 30 * time.Second
	cfg.RecurringMaxFailures = 3
	assert.NoError(t, cfg.Validate())
}
