package postgres

import (
	"errors"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrorClassification тип для классификации ошибок
type PGErrorClassification int

const (
	// NonRetriable - операцию не следует повторять
	NonRetriable PGErrorClassification = iota

	// Retriable - операцию можно повторить
	Retriable
)

// PostgresErrorClassifier классификатор ошибок PostgreSQL
type PostgresErrorClassifier struct{}

// NewPostgresErrorClassifier создаёт классификатор ошибок PostgreSQL.
func NewPostgresErrorClassifier() *PostgresErrorClassifier {
	return &PostgresErrorClassifier{}
}

// Classify классифицирует ошибку и возвращает PGErrorClassification
func (c *PostgresErrorClassifier) Classify(err error) PGErrorClassification {
	if err == nil {
		return NonRetriable
	}

	// Проверяем и конвертируем в pgconn.PgError, если это возможно
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return ClassifyPgError(pgErr)
	}

	// По умолчанию считаем ошибку неповторяемой
	return NonRetriable
}

// ClassifyPgError классифицирует ошибку по SQL-коду (SQLSTATE): ошибки
// соединения (класс 08), откатов транзакций (класс 40: serialization
// failure, deadlock) и 57P03 (cannot connect now) считаются retriable;
// ошибки данных (класс 22), нарушения ограничений (класс 23), синтаксические
// (класс 42) и все прочие — non-retriable.
func ClassifyPgError(pgErr *pgconn.PgError) PGErrorClassification {
	// Коды ошибок PostgreSQL: https://www.postgresql.org/docs/current/errcodes-appendix.html

	switch pgErr.Code {
	// Класс 08 - Ошибки соединения
	case pgerrcode.ConnectionException,
		pgerrcode.ConnectionDoesNotExist,
		pgerrcode.ConnectionFailure:
		return Retriable

	// Класс 40 - Откат транзакции
	case pgerrcode.TransactionRollback, // 40000
		pgerrcode.SerializationFailure, // 40001
		pgerrcode.DeadlockDetected:     // 40P01
		return Retriable

	// Класс 57 - Ошибка оператора
	case pgerrcode.CannotConnectNow: // 57P03
		return Retriable
	}

	// Следующие классы ошибок и ошибки, не подпадающие под определенные выше, считаем неповторяемыми:
	// Класс 22 - Ошибки данных
	// Класс 23 - Нарушение ограничений целостности
	// Класс 42 - Синтаксические ошибки
	return NonRetriable
}
