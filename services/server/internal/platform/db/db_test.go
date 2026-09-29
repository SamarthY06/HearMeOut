package db

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestApplyPoolOptions(t *testing.T) {
	cfg, err := pgxpool.ParseConfig("postgres://u:p@localhost:5432/x?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	applyPoolOptions(cfg, PoolOptions{MaxConns: 60, MinConns: 4, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if cfg.MaxConns != 60 || cfg.MinConns != 4 || cfg.MaxConnLifetime != time.Hour || cfg.MaxConnIdleTime != time.Minute {
		t.Fatalf("options not applied: max=%d min=%d life=%v idle=%v",
			cfg.MaxConns, cfg.MinConns, cfg.MaxConnLifetime, cfg.MaxConnIdleTime)
	}
}

func TestPoolOptionsDefaults(t *testing.T) {
	got := PoolOptions{}.withDefaults()
	if got != DefaultPoolOptions {
		t.Fatalf("zero options = %+v, want %+v", got, DefaultPoolOptions)
	}
	// MinConns is clamped to MaxConns so pgx never rejects the config.
	got = PoolOptions{MaxConns: 3, MinConns: 10}.withDefaults()
	if got.MinConns != 3 {
		t.Fatalf("MinConns = %d, want clamped to 3", got.MinConns)
	}
}
