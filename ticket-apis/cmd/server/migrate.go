package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/hexember/ticket-booking/ticket-apis/migrations"
)

func migrateCommand(cfg config, args []string) error {
	if len(args) != 1 || (args[0] != "up" && args[0] != "down") {
		return errors.New("usage: server migrate up|down")
	}
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	u, err := url.Parse(cfg.DatabaseURL)
	if err != nil {
		return errors.New("DATABASE_URL cannot be parsed")
	}
	u.Scheme = "pgx5" // picks golang-migrate's pgx driver
	m, err := migrate.NewWithSourceInstance("iofs", src, u.String())
	if err != nil {
		return err
	}
	defer m.Close()

	if args[0] == "up" {
		err = m.Up()
	} else {
		err = m.Down()
	}
	switch {
	// ErrNotExist: there are no migration files until phase 2.
	case errors.Is(err, migrate.ErrNoChange), errors.Is(err, fs.ErrNotExist):
		fmt.Println("migrate: nothing to do")
		return nil
	case err != nil:
		return fmt.Errorf("migrate %s: %w", args[0], err)
	}
	fmt.Println("migrate:", args[0], "done")
	return nil
}
