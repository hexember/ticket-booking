package main

import (
	"errors"
	"fmt"

	"github.com/hexember/ticket-booking/ticket-apis/migrations"
)

func migrateCommand(cfg config, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: server migrate up|down")
	}
	var err error
	switch args[0] {
	case "up":
		err = migrations.Up(cfg.DatabaseURL)
	case "down":
		err = migrations.Down(cfg.DatabaseURL)
	default:
		return errors.New("usage: server migrate up|down")
	}
	if err != nil {
		return fmt.Errorf("migrate %s: %w", args[0], err)
	}
	fmt.Println("migrate:", args[0], "done")
	return nil
}
