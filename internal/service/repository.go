package service

import (
	"context"

	models "github.com/strbnm/metrics/internal/model"
)

// Repository — контракт хранилища метрик.
// Реализации в package repository: MemStorage (память процесса),
// FileStorage (память + JSON-файл), DBStorage (PostgreSQL).
type Repository interface {
	// Save сохраняет метрику: gauge — перезапись значения,
	// counter — увеличение на дельту.
	Save(ctx context.Context, metric models.Metrics) error
	// Get возвращает сохранённую метрику по имени и типу;
	// ошибка — если метрика не найдена.
	Get(ctx context.Context, id string, mType string) (models.Metrics, error)
	// List возвращает все сохранённые метрики.
	List(ctx context.Context) ([]models.Metrics, error)
	// SaveBatch применяет пакет метрик атомарно:
	// при ошибке хранилище остаётся неизменным.
	SaveBatch(ctx context.Context, metrics []models.Metrics) error
}
