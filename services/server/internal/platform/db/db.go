// Package db provides a pgx connection pool and health check.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool is the application database handle.
type Pool struct {
	*pgxpool.Pool
}

// PoolOptions tunes the pgx pool. A zero field falls back to the matching
// DefaultPoolOptions value, so callers only set what they want to override.
type PoolOptions struct {
	// MaxConns caps open connections from this process. Size it against
	// Postgres max_connections across every process sharing the database.
	MaxConns int32
	// MinConns keeps a few warm connections so the first requests after an
	// idle period skip the TCP + auth handshake.
	MinConns int32
	// MaxConnLifetime recycles connections periodically so server-side memory
	// growth, failovers and DNS changes are picked up (pgx adds jitter).
	MaxConnLifetime time.Duration
	// MaxConnIdleTime closes connections idle for longer than this.
	MaxConnIdleTime time.Duration
}

// DefaultPoolOptions are the production defaults (see the config DB_* env vars).
var DefaultPoolOptions = PoolOptions{
	MaxConns:        40,
	MinConns:        2,
	MaxConnLifetime: 30 * time.Minute,
	MaxConnIdleTime: 5 * time.Minute,
}

// withDefaults fills zero fields from DefaultPoolOptions and keeps MinConns
// within MaxConns (pgx rejects MinConns > MaxConns).
func (o PoolOptions) withDefaults() PoolOptions {
	if o.MaxConns <= 0 {
		o.MaxConns = DefaultPoolOptions.MaxConns
	}
	if o.MinConns <= 0 {
		o.MinConns = DefaultPoolOptions.MinConns
	}
	if o.MinConns > o.MaxConns {
		o.MinConns = o.MaxConns
	}
	if o.MaxConnLifetime <= 0 {
		o.MaxConnLifetime = DefaultPoolOptions.MaxConnLifetime
	}
	if o.MaxConnIdleTime <= 0 {
		o.MaxConnIdleTime = DefaultPoolOptions.MaxConnIdleTime
	}
	return o
}

// New opens a pgx pool with DefaultPoolOptions and verifies connectivity.
func New(ctx context.Context, databaseURL string) (*Pool, error) {
	return NewWithOptions(ctx, databaseURL, DefaultPoolOptions)
}

// NewWithOptions opens a pgx pool tuned by opts and verifies connectivity.
func NewWithOptions(ctx context.Context, databaseURL string, opts PoolOptions) (*Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("db: parse config: %w", err)
	}
	applyPoolOptions(cfg, opts)

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: connect: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return &Pool{Pool: pool}, nil
}

// applyPoolOptions copies opts (with defaults filled) onto a parsed pgx config.
func applyPoolOptions(cfg *pgxpool.Config, opts PoolOptions) {
	opts = opts.withDefaults()
	cfg.MaxConns = opts.MaxConns
	cfg.MinConns = opts.MinConns
	cfg.MaxConnLifetime = opts.MaxConnLifetime
	cfg.MaxConnIdleTime = opts.MaxConnIdleTime
}

// HealthCheck reports database connectivity for readiness probes.
func (p *Pool) HealthCheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return p.Ping(ctx)
}
