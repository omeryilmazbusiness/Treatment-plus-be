package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/golang-migrate/migrate/v4"

	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/logger"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/postgres"
)

func main() {
	dir := flag.String("dir", "", "optional migrations directory (defaults to embedded db/migrations)")
	command := flag.String("command", "up", "up|down|version")
	flag.Parse()

	cfg, err := config.LoadDatabase()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	log := logger.New(cfg.App.LogLevel, cfg.App.LogFormat)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		log.Error("postgres connect failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if *command == "up" && *dir == "" {
		if err := postgres.MigrateUp(ctx, pool, log); err != nil {
			log.Error("migrate failed", "command", *command, "error", err)
			os.Exit(1)
		}
		return
	}

	log.Info("migrate starting", "command", *command, "dir", *dir)
	m, err := postgres.NewMigrator(pool, *dir)
	if err != nil {
		log.Error("migrate open", "error", err, "dir", *dir)
		os.Exit(1)
	}
	defer func() { _, _ = m.Close() }()

	beforeVer, beforeDirty, beforeErr := m.Version()
	if errors.Is(beforeErr, migrate.ErrNilVersion) {
		log.Info("migrate current version", "version", "none", "dirty", false)
	} else if beforeErr != nil {
		log.Warn("migrate version check failed", "error", beforeErr)
	} else {
		log.Info("migrate current version", "version", beforeVer, "dirty", beforeDirty)
	}

	switch *command {
	case "up":
		err = m.Up()
	case "down":
		err = m.Steps(-1)
	case "version":
		if beforeErr == nil || errors.Is(beforeErr, migrate.ErrNilVersion) {
			return
		}
		err = beforeErr
	default:
		err = fmt.Errorf("unknown command %q", *command)
	}

	if errors.Is(err, migrate.ErrNoChange) {
		log.Info("migrate no change", "command", *command, "version", beforeVer, "dirty", beforeDirty)
		return
	}
	if err != nil {
		log.Error("migrate failed", "command", *command, "error", err)
		os.Exit(1)
	}

	afterVer, afterDirty, afterErr := m.Version()
	if errors.Is(afterErr, migrate.ErrNilVersion) {
		log.Info("migrate ok", "command", *command, "version", "none", "dirty", false)
		return
	}
	log.Info("migrate ok", "command", *command, "version", afterVer, "dirty", afterDirty)
}
