package db

import (
	"fmt"

	config "github.com/ChisomoM/kantemba360/backend/pkg"

	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Open connects to Postgres and sets up the connection pool. Each binary
// (api, worker, migrate) opens one pool at startup and shares it.
//
// Multi-tenancy is enforced per query: handlers get a tenant-scoped session
// from TenantMiddleware (see ForTenant).
func Open(cfg *config.Config, logger *zap.SugaredLogger) (*gorm.DB, error) {
	// Warn only: Info would print every query with its values, password
	// and token hashes included.
	level := gormlogger.Warn
	database, err := gorm.Open(postgres.Open(cfg.DatabaseURL()), &gorm.Config{
		Logger: gormlogger.Default.LogMode(level),
	})
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}

	sqlDB, err := database.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(cfg.DBPoolMaxOpen)
	sqlDB.SetMaxIdleConns(cfg.DBPoolMaxIdle)

	logger.Infof("Connected to database %s:%s/%s", cfg.DBHost, cfg.DBPort, cfg.DBName)
	return database, nil
}
