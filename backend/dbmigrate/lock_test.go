package dbmigrate

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAcquire_RejectsNonPositiveTimeout(t *testing.T) {
	_, err := Acquire(context.Background(), nil, LockKey, 0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be positive")
}

// openTestDB needs a real PostgreSQL. Set TEST_DATABASE_URL to run it.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; advisory lock test needs PostgreSQL")
	}
	gdb, err := gorm.Open(postgres.Open(url), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := gdb.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return sqlDB
}

func TestAcquire_SecondCallerWaitsThenTimesOut(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	release, err := Acquire(ctx, db, LockKey, DefaultTimeout)
	require.NoError(t, err)

	// A second session must not get the lock while the first holds it.
	start := time.Now()
	_, err = Acquire(ctx, db, LockKey, 300*time.Millisecond)
	assert.True(t, errors.Is(err, ErrLockTimeout), "got %v", err)
	assert.GreaterOrEqual(t, time.Since(start), 300*time.Millisecond)

	require.NoError(t, release())
}

func TestAcquire_ReleasedLockCanBeTakenAgain(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	release, err := Acquire(ctx, db, LockKey, DefaultTimeout)
	require.NoError(t, err)
	require.NoError(t, release())

	again, err := Acquire(ctx, db, LockKey, DefaultTimeout)
	require.NoError(t, err)
	require.NoError(t, again())
}

func TestAcquire_HonoursContextCancellation(t *testing.T) {
	db := openTestDB(t)

	release, err := Acquire(context.Background(), db, LockKey, DefaultTimeout)
	require.NoError(t, err)
	defer func() { require.NoError(t, release()) }()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Acquire(ctx, db, LockKey, DefaultTimeout)
	assert.True(t, errors.Is(err, context.Canceled), "got %v", err)
}
