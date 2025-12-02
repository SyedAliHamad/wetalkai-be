package main

import (
	"database/sql"
	"log"
	"os"
	"strconv"

	_ "github.com/lib/pq" // Postgres driver

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/file"
	"go.uber.org/zap"

	"github.com/salihamad/ai-agent/infra/config"
	pkglogger "github.com/salihamad/ai-agent/pkg/logger"
)

func main() {
	// Load app config
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	// Logger
	logger, _ := pkglogger.NewProduction("info")
	logger.Info("Running migrations...")

	// Open DB using database/sql (REQUIRED by golang-migrate)
	db, err := sql.Open("postgres", cfg.PostgresDSN)
	if err != nil {
		logger.Fatal("failed to connect to database", zap.Error(err))
	}
	defer db.Close()

	// Verify DB connection
	if err := db.Ping(); err != nil {
		logger.Fatal("database ping failed", zap.Error(err))
	}

	// Migration driver
	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		logger.Fatal("failed to create migration driver", zap.Error(err))
	}

	// Path to migrations (keep your folder structure)
	migrationPath := "./infra/db/migrations"

	// Register "file://" source
	_, err = (&file.File{}).Open("file://" + migrationPath)
	if err != nil {
		logger.Fatal("failed to open migrations folder", zap.Error(err))
	}

	m, err := migrate.NewWithDatabaseInstance(
		"file://"+migrationPath,
		"postgres",
		driver,
	)
	if err != nil {
		logger.Fatal("failed to initialize migration engine", zap.Error(err))
	}

	// Parse command
	cmd := "up"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	switch cmd {
	case "up":
		logger.Info("Applying migrations...")
		if err := m.Up(); err != nil && err != migrate.ErrNoChange {
			logger.Fatal("migration failed", zap.Error(err))
		}
		logger.Info("Migrations applied successfully")

	case "down":
		logger.Warn("Rolling back last migration...")
		if err := m.Steps(-1); err != nil {
			logger.Fatal("rollback failed", zap.Error(err))
		}
		logger.Info("Rollback successful")

	case "force":
		if len(os.Args) < 3 {
			logger.Fatal("usage: migrate force <version>")
		}
		version := os.Args[2]
		logger.Warn("Forcing version...", zap.String("version", version))
		verNum, err := strconv.Atoi(version)
		if err != nil {
			logger.Fatal("invalid version number", zap.Error(err))
		}
		if err := m.Force(verNum); err != nil {
			logger.Fatal("force failed", zap.Error(err))
		}
		logger.Info("Force successful")

	default:
		logger.Fatal("unknown command. Use: up | down | force")
	}
}
