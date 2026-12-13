package postgres

import (
	"database/sql"

	"github.com/pressly/goose/v3"
	"github.com/strbnm/metrics/migrations"
)

// RunMigrations применяет встроенные SQL-миграции (пакет migrations)
// к базе через goose. Миграции идемпотентны: уже применённые пропускаются.
func RunMigrations(db *sql.DB) error {
	goose.SetBaseFS(migrations.Files)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if err := goose.Up(db, "."); err != nil {
		return err
	}
	return nil
}
