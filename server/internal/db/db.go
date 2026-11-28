// Package db owns the Postgres connection pool, the SQL migrator and every
// query the server runs. Table and column names are the ones Prisma created.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
)

// Connect opens a pool. The session time zone is pinned to UTC because the
// Prisma columns are TIMESTAMP(3) without time zone holding UTC values.
func Connect(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	clean, schema, err := config.NormalizeDatabaseURL(databaseURL)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(clean)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	if schema != "" {
		cfg.ConnConfig.RuntimeParams["search_path"] = schema
	}
	if cfg.MaxConnLifetime == 0 || cfg.MaxConnLifetime > 30*time.Minute {
		cfg.MaxConnLifetime = 30 * time.Minute
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}
