package db

import (
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// DatabaseConfig — параметры пула соединений PostgreSQL.
type DatabaseConfig struct {
	// DatabaseDSN — строка подключения; пусто — хранилище в БД не используется.
	DatabaseDSN string
	// MaxOpenConnections — максимум открытых соединений.
	MaxOpenConnections int
	// MaxIdleConnections — максимум простаивающих соединений.
	MaxIdleConnections int
	// ConnMaxLifetime — максимальное время жизни соединения.
	ConnMaxLifetime time.Duration
	// ConnMaxIdleTime — максимальное время простоя соединения.
	ConnMaxIdleTime time.Duration
}

// DefaultConfig возвращает конфигурацию пула со значениями по умолчанию
// для заданного DSN.
func DefaultConfig(dsn string) *DatabaseConfig {
	return &DatabaseConfig{
		DatabaseDSN:        dsn,
		MaxOpenConnections: 10,
		MaxIdleConnections: 5,
		ConnMaxLifetime:    5 * time.Minute,
		ConnMaxIdleTime:    1 * time.Minute,
	}
}
