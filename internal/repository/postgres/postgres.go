package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/strbnm/metrics/internal/config/db"
)

// NewPostgresConnection открывает соединение к PostgreSQL с параметрами пула
// из cfg и проверяет его доступность ping'ом с таймаутом 3 с. При неудачном
// ping соединение закрывается и возвращается ошибка.
func NewPostgresConnection(cfg *db.DatabaseConfig) (*sql.DB, error) {
	db, err := sql.Open("pgx", cfg.DatabaseDSN)
	if err != nil {
		return nil, fmt.Errorf("db: open failed: %w", err)
	}

	db.SetMaxOpenConns(cfg.MaxOpenConnections)
	db.SetMaxIdleConns(cfg.MaxIdleConnections)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	db.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	pingCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("db: ping failed: %w", err)
	}

	return db, nil
}
