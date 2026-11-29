package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"

	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
	"github.com/treatment-plus/treatment-plus-be/internal/platform/logger"
)

func main() {
	dir := flag.String("dir", "db/migrations", "migrations directory")
	command := flag.String("command", "up", "up|down|version")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	log := logger.New(cfg.App.LogLevel, cfg.App.LogFormat)

	source := "file://" + *dir
	log.Info("migrate starting", "command", *command, "dir", *dir)
	m, err := migrate.New(source, cfg.Database.URL)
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
