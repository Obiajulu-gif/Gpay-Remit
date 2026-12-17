// Command migrate runs a migration tool while holding the migration advisory
// lock, so concurrent deploys run migrations one at a time (#527).
//
// Usage (DATABASE_URL must be set; MIGRATION_LOCK_TIMEOUT is optional, a Go
// duration such as "2m"):
//
//	go run ./cmd/migrate -- migrate -path migrations -database "$DATABASE_URL" up
//
// The lock is released when the command exits. If this process dies while
// holding it, PostgreSQL drops the lock with the connection.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/Gpay-Remit/gpay-remit/dbmigrate"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: migrate -- <command> [args...]")
		return 2
	}

	url := os.Getenv("DATABASE_URL")
	if url == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		return 2
	}

	timeout := dbmigrate.DefaultTimeout
	if raw := os.Getenv("MIGRATION_LOCK_TIMEOUT"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			fmt.Fprintf(os.Stderr, "MIGRATION_LOCK_TIMEOUT must be a positive Go duration (got %q)\n", raw)
			return 2
		}
		timeout = parsed
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	gdb, err := gorm.Open(postgres.Open(url), &gorm.Config{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect to database: %v\n", err)
		return 1
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		fmt.Fprintf(os.Stderr, "get sql.DB: %v\n", err)
		return 1
	}
	defer sqlDB.Close()

	fmt.Fprintf(os.Stderr, "waiting up to %s for the migration lock\n", timeout)
	release, err := dbmigrate.Acquire(ctx, sqlDB, dbmigrate.LockKey, timeout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "migrations not run: %v\n", err)
		return 1
	}

	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	runErr := cmd.Run()

	if err := release(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
	}
	if runErr != nil {
		fmt.Fprintf(os.Stderr, "migration command failed: %v\n", runErr)
		return 1
	}
	return 0
}
