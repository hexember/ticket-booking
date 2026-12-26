// Package migrations holds the numbered schema changes and runs them.
package migrations

import (
	"embed"
	"errors"
	"net/url"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

//go:embed *.sql
var files embed.FS

// Up applies every migration the database does not have yet.
func Up(databaseURL string) error { return run(databaseURL, (*migrate.Migrate).Up) }

// Down rolls every migration back, which deletes all data.
func Down(databaseURL string) error { return run(databaseURL, (*migrate.Migrate).Down) }

func run(databaseURL string, step func(*migrate.Migrate) error) error {
	src, err := iofs.New(files, ".")
	if err != nil {
		return err
	}
	u, err := url.Parse(databaseURL)
	if err != nil {
		return errors.New("the database URL cannot be parsed")
	}
	u.Scheme = "pgx5" // picks golang-migrate's pgx driver
	m, err := migrate.NewWithSourceInstance("iofs", src, u.String())
	if err != nil {
		return err
	}
	defer m.Close()
	if err := step(m); !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}
