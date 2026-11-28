// Package db owns the Postgres connection pool, the SQL migrator and every
// query the server runs. Table and column names are the ones Prisma created.
package db

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
)

// PoolOptions tune the pool. The zero value keeps the defaults.
type PoolOptions struct {
	// MaxConns caps the pool. 0 keeps the URL's pool_max_conns, or pgx's
	// default when the URL does not set one.
	MaxConns int32
	// ExecMode is a pgx query exec mode name (cache_statement,
	// cache_describe, describe_exec, exec, simple_protocol). Empty or
	// "auto" picks cache_describe for a transaction pooler (a Neon
	// "-pooler" host or a Prisma-style pgbouncer=true URL) and leaves the
	// pgx default (cache_statement) otherwise. A default_query_exec_mode
	// in the URL always wins.
	ExecMode string
}

// Connect opens a pool with the default options.
func Connect(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return ConnectWith(ctx, databaseURL, PoolOptions{})
}

// ConnectWith opens a pool. The session time zone is pinned to UTC because
// the Prisma columns are TIMESTAMP(3) without time zone holding UTC values.
//
// sslmode and channel_binding are read from the URL by pgx itself
// (channel_binding=require makes pgx insist on SCRAM-SHA-256-PLUS, as Neon
// URLs ask for), so they need no handling here.
func ConnectWith(ctx context.Context, databaseURL string, opts PoolOptions) (*pgxpool.Pool, error) {
	pooled := IsTransactionPooler(databaseURL)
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
	if !hasParam(clean, "pool_max_conn_idle_time") {
		// Idle connections are closed after a few minutes so a serverless
		// database (Neon) can scale to zero when the app is quiet.
		cfg.MaxConnIdleTime = 5 * time.Minute
	}
	if opts.MaxConns > 0 && !hasParam(clean, "pool_max_conns") {
		cfg.MaxConns = opts.MaxConns
		if cfg.MinConns > cfg.MaxConns {
			cfg.MinConns = cfg.MaxConns
		}
	}
	if !hasParam(clean, "default_query_exec_mode") {
		mode, err := execMode(opts.ExecMode, pooled)
		if err != nil {
			return nil, err
		}
		if mode != 0 {
			cfg.ConnConfig.DefaultQueryExecMode = mode
		}
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// IsTransactionPooler reports whether the URL points at a PgBouncer-style
// transaction pooler, where named prepared statements and session state
// (advisory locks, SET) cannot be relied on: a Neon pooled host
// ("ep-...-pooler.region.aws.neon.tech") or a Prisma-style pgbouncer=true.
func IsTransactionPooler(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Query().Get("pgbouncer"), "true") {
		return true
	}
	host := strings.ToLower(u.Hostname())
	first, _, _ := strings.Cut(host, ".")
	return strings.HasSuffix(first, "-pooler")
}

func hasParam(raw, key string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Query().Has(key)
}

// execMode maps a mode name to pgx. 0 means "keep the pgx default".
func execMode(name string, pooled bool) (pgx.QueryExecMode, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto":
		if pooled {
			// Describe once per connection and cache only the parameter
			// and result types; every execution sends its own unnamed
			// Parse/Bind/Execute in one round trip, so it works when the
			// pooler hands each transaction a different server session.
			return pgx.QueryExecModeCacheDescribe, nil
		}
		return 0, nil
	case "cache_statement":
		return pgx.QueryExecModeCacheStatement, nil
	case "cache_describe":
		return pgx.QueryExecModeCacheDescribe, nil
	case "describe_exec":
		return pgx.QueryExecModeDescribeExec, nil
	case "exec":
		return pgx.QueryExecModeExec, nil
	case "simple_protocol":
		return pgx.QueryExecModeSimpleProtocol, nil
	}
	return 0, fmt.Errorf("DB_QUERY_EXEC_MODE %q is not one of auto, cache_statement, cache_describe, describe_exec, exec, simple_protocol", name)
}
