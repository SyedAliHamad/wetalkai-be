package main

import (
	"context"
	"log"
	"os"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"go.uber.org/zap"

	"github.com/salihamad/ai-agent/infra/config"
	pkglogger "github.com/salihamad/ai-agent/pkg/logger"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	// Load config (same config.go used by main server)
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	// Logger
	logger, _ := pkglogger.NewProduction("info")
	logger.Info("Running migrations...")

	// Connect to Postgres
	pool, err := pgxpool.New(context.Background(), cfg.PostgresDSN)
	if err != nil {
		logger.Fatal("failed to connect to Postgres", zap.Error(err))
	}
	defer pool.Close()

	// Migration DB driver
	dbInstance, err := pool.Acquire(context.Background())
	if err != nil {
		logger.Fatal("failed to acquire DB connection", zap.Error(err))
	}
	defer dbInstance.Release()

	driver, err := postgres.WithInstance(dbInstance.Conn().PgConn().Conn(), &postgres.Config{})
	if err != nil {
		logger.Fatal("failed to create migration driver", zap.Error(err))
	}

	// Path to migrations folder
	migrationPath := "file://internal/infra/db/migrations"

	m, err := migrate.NewWithDatabaseInstance(
		migrationPath,
		"postgres",
		driver,
	)
	if err != nil {
		logger.Fatal("failed to initialize migrate", zap.Error(err))
	}

	// Command: migrate up
	if len(os.Args) == 1 || os.Args[1] == "up" {
		logger.Info("applying migrations...")
		if err := m.Up(); err != nil && err != migrate.ErrNoChange {
			logger.Fatal("migration failed", zap.Error(err))
		}
		logger.Info("migrations applied successfully")
		return
	}

	// Command: migrate down
	if os.Args[1] == "down" {
		logger.Warn("rolling back last migration...")
		if err := m.Steps(-1); err != nil {
			logger.Fatal("rollback failed", zap.Error(err))
		}
		logger.Info("rollback successful")
		return
	}

	logger.Fatal("unknown command. use: migrate up | migrate down")
}
