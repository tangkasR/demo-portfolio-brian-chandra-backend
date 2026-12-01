// Package database configures and manages PostgreSQL connection pools for Neon serverless.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"portfolio-brian-backend/internal/config"
)

const defaultConnLifetimeJitter = 2 * time.Minute

// NewPool creates a conservative, serverless-friendly pgxpool connected to Neon PostgreSQL.
func NewPool(ctx context.Context, cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		// Do not wrap the raw parse error because it can contain credentials from DATABASE_URL.
		return nil, errors.New("parse database pool config: invalid DATABASE_URL")
	}

	jitter := defaultConnLifetimeJitter
	if cfg.MaxConnLifetime > 0 && jitter >= cfg.MaxConnLifetime {
		jitter = cfg.MaxConnLifetime / 4
	}

	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	poolCfg.MaxConnLifetimeJitter = jitter
	poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	poolCfg.HealthCheckPeriod = cfg.HealthCheckPeriod
	poolCfg.ConnConfig.ConnectTimeout = cfg.ConnectTimeout
	// Use simple/unnamed statement execution to avoid prepared statement conflicts on PgBouncer transaction pooling.
	poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres database: %w", err)
	}

	return pool, nil
}
