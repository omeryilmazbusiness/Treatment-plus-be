package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/golang-migrate/migrate/v4"
	pgxv5 "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/treatment-plus/treatment-plus-be/db/migrations"
)

// NewMigrator builds a golang-migrate instance backed by the existing pgx/v5 pool
// (avoiding lib/pq sslmode mismatches on private networks).
// If dir is empty, embedded SQL migrations from db/migrations are used.
func NewMigrator(pool *pgxpool.Pool, dir string) (*migrate.Migrate, error) {
	sqlDB := stdlib.OpenDBFromPool(pool)
	driver, err := pgxv5.WithInstance(sqlDB, &pgxv5.Config{})
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate: pgx driver: %w", err)
	}

	if dir != "" {
		m, err := migrate.NewWithDatabaseInstance("file://"+dir, "pgx5", driver)
		if err != nil {
			_ = driver.Close()
			return nil, fmt.Errorf("migrate: open file source %q: %w", dir, err)
		}
		return m, nil
	}

	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		_ = driver.Close()
		return nil, fmt.Errorf("migrate: open embedded source: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "pgx5", driver)
	if err != nil {
		_ = src.Close()
		_ = driver.Close()
		return nil, fmt.Errorf("migrate: init: %w", err)
	}
	return m, nil
}

// MigrateUp runs pending embedded SQL migrations against pool and logs target DB,
// before/after schema_migrations version, and resulting public tables.
func MigrateUp(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}

	cfg := pool.Config().ConnConfig
	log.Info("migrate starting",
		"db_host", cfg.Host,
		"db_port", cfg.Port,
		"db_name", cfg.Database,
		"db_user", cfg.User,
	)

	m, err := NewMigrator(pool, "")
	if err != nil {
		return err
	}
	defer func() { _, _ = m.Close() }()

	beforeVer, beforeDirty, beforeErr := m.Version()
	if errors.Is(beforeErr, migrate.ErrNilVersion) {
		log.Info("migrate current version", "version", "none", "dirty", false)
	} else if beforeErr != nil {
		log.Warn("migrate version check failed", "error", beforeErr)
	} else {
		log.Info("migrate current version", "version", beforeVer, "dirty", beforeDirty)
		if beforeVer > 2 {
			if existingTables, err := listPublicTables(ctx, pool); err == nil && slices.Contains(existingTables, "tp_users") {
				log.Info("reconciling squashed schema_migrations version to 1", "previous_version", beforeVer)
				if fErr := m.Force(1); fErr != nil {
					log.Warn("migrate force version 1 failed", "error", fErr)
				}
			}
		}
	}

	upErr := m.Up()
	changed := true
	if errors.Is(upErr, migrate.ErrNoChange) {
		changed = false
		upErr = nil
	}
	if upErr != nil {
		return fmt.Errorf("migrate up: %w", upErr)
	}

	afterVer, afterDirty, afterErr := m.Version()
	if errors.Is(afterErr, migrate.ErrNilVersion) {
		log.Info("migrate finished", "changed", changed, "version", "none", "dirty", false)
	} else {
		log.Info("migrate finished", "changed", changed, "version", afterVer, "dirty", afterDirty)
	}

	tables, tblErr := listPublicTables(ctx, pool)
	if tblErr != nil {
		log.Warn("migrate table check failed", "error", tblErr)
		return nil
	}
	log.Info("database public tables", "count", len(tables), "tables", tables)
	if !slices.Contains(tables, "tp_users") {
		log.Error("expected table tp_users missing after migrate",
			"schema_migrations_version", afterVer,
			"schema_migrations_dirty", afterDirty,
			"tables", tables,
			"hint", "if schema_migrations has a stale version from before migration squash, drop schema_migrations (or reset public schema) and redeploy",
		)
	}
	return nil
}

func listPublicTables(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, `
		SELECT tablename
		FROM pg_tables
		WHERE schemaname = 'public'
		ORDER BY tablename
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

