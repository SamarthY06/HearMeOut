// Command migrate applies pending SQL migrations (db/migrations/*.up.sql) in
// version order, tracked in a schema_migrations table. Replaces the previous
// by-hand psql workflow.
//
// Usage:
//
//	migrate                 # apply all pending *.up.sql
//	migrate -baseline       # mark ALL present migrations as applied WITHOUT
//	                        # running them (adopt an existing, hand-migrated DB)
//	migrate -dir <path>     # migrations dir (default: $MIGRATIONS_DIR or db/migrations)
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hearmeout/hearmeout/services/server/internal/platform/db"
)

func main() {
	baseline := flag.Bool("baseline", false, "mark migrations as applied without running them")
	through := flag.String("through", "", "with -baseline, only mark versions <= this (e.g. 0010_session_feedback)")
	dir := flag.String("dir", getenv("MIGRATIONS_DIR", "db/migrations"), "migrations directory")
	flag.Parse()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		fail("config", fmt.Errorf("DATABASE_URL not set"))
	}
	ctx := context.Background()
	pool, err := db.New(ctx, dsn)
	if err != nil {
		fail("postgres", err)
	}
	defer pool.Close()

	if err := exec(ctx, pool, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		fail("ensure schema_migrations", err)
	}

	versions, err := pending(ctx, pool, *dir)
	if err != nil {
		fail("scan migrations", err)
	}
	if len(versions) == 0 {
		fmt.Println("migrate: nothing to do (up to date)")
		return
	}

	for _, m := range versions {
		if *baseline {
			if *through != "" && m.version > *through {
				continue
			}
			if err := exec(ctx, pool, insertVersionSQL(m.version)); err != nil {
				fail("baseline "+m.version, err)
			}
			fmt.Printf("  baselined %s (not executed)\n", m.version)
			continue
		}
		sqlText, err := os.ReadFile(m.path)
		if err != nil {
			fail("read "+m.path, err)
		}
		// Wrap the migration + its bookkeeping in one transactional batch (simple
		// protocol, so multi-statement DDL works and a failure rolls everything back).
		batch := "BEGIN;\n" + string(sqlText) + "\n" + insertVersionSQL(m.version) + "\nCOMMIT;"
		if err := exec(ctx, pool, batch); err != nil {
			fail("apply "+m.version, err)
		}
		fmt.Printf("  applied %s\n", m.version)
	}
	fmt.Printf("migrate: done (%d migration(s))\n", len(versions))
}

type migration struct {
	version string
	path    string
}

func pending(ctx context.Context, pool *db.Pool, dir string) ([]migration, error) {
	entries, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil {
		return nil, err
	}
	sort.Strings(entries)
	applied, err := appliedSet(ctx, pool)
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, p := range entries {
		v := strings.TrimSuffix(filepath.Base(p), ".up.sql")
		if applied[v] {
			continue
		}
		out = append(out, migration{version: v, path: p})
	}
	return out, nil
}

func appliedSet(ctx context.Context, pool *db.Pool) (map[string]bool, error) {
	rows, err := pool.Pool.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	set := map[string]bool{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		set[v] = true
	}
	return set, rows.Err()
}

func insertVersionSQL(v string) string {
	return fmt.Sprintf("INSERT INTO schema_migrations(version) VALUES ('%s') ON CONFLICT DO NOTHING;", v)
}

// exec runs a (possibly multi-statement) SQL batch via the simple protocol.
func exec(ctx context.Context, pool *db.Pool, sqlText string) error {
	conn, err := pool.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	_, err = conn.Conn().PgConn().Exec(ctx, sqlText).ReadAll()
	return err
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func fail(stage string, err error) {
	fmt.Fprintf(os.Stderr, "migrate: %s: %v\n", stage, err)
	os.Exit(1)
}
