// Package settings is a tiny global key/value store for operator-controlled
// application flags, backed by the app_settings table. Keys are read by both the
// admin plane (to render/toggle switches) and internal service planes (e.g. the
// analysis worker checking whether call transcription is enabled).
//
// The safe default for every flag is OFF: an ABSENT key reads as false, so a
// feature stays disabled until an operator explicitly turns it on.
package settings

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Known setting keys.
const (
	// KeyTranscriptionEnabled is the global call-transcription switch
	// ('true' | 'false'; absent => false).
	KeyTranscriptionEnabled = "transcription_enabled"
)

// Repo reads and writes global app settings on the shared pgx pool.
type Repo struct {
	pool *pgxpool.Pool
}

// NewRepo builds the settings repo.
func NewRepo(pool *pgxpool.Pool) *Repo {
	return &Repo{pool: pool}
}

// Get returns a setting's value and whether the key exists. A missing key
// returns ("", false, nil) rather than an error, so callers can apply their own
// default.
func (r *Repo) Get(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := r.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key=$1`, key).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("settings: get %q: %w", key, err)
	}
	return value, true, nil
}

// Set upserts a setting's value and bumps updated_at.
func (r *Repo) Set(ctx context.Context, key, value string) error {
	_, err := r.pool.Exec(ctx,
		`INSERT INTO app_settings (key, value, updated_at) VALUES ($1,$2,now())
		 ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`,
		key, value)
	if err != nil {
		return fmt.Errorf("settings: set %q: %w", key, err)
	}
	return nil
}

// TranscriptionEnabled reports whether the global call-transcription switch is
// on. An absent key (or any value other than 'true') reads as false, keeping
// transcription off by default.
func (r *Repo) TranscriptionEnabled(ctx context.Context) (bool, error) {
	value, ok, err := r.Get(ctx, KeyTranscriptionEnabled)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	return value == "true", nil
}
