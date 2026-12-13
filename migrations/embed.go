package migrations

import "embed"

// Files — встроенные SQL-миграции; применяются postgres.RunMigrations.
//
//go:embed *.sql
var Files embed.FS
