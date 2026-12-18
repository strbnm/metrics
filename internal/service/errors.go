package service

import "errors"

// Ошибки валидации метрик на уровне сервиса.
// Хендлеры сопоставляют их через errors.Is для выбора HTTP-кода ответа.
var (
	// ErrInvalidMetricValue — значение не парсится как число для данного типа.
	ErrInvalidMetricValue = errors.New("service: invalid metric value")
	// ErrInvalidMetricType — тип метрики не counter и не gauge.
	ErrInvalidMetricType = errors.New("service: invalid metric type")
	// ErrEmptyMetricValue — значение метрики не передано.
	ErrEmptyMetricValue = errors.New("service: metric value is empty")
	// ErrEmptyMetricName — имя метрики пустое.
	ErrEmptyMetricName = errors.New("service: metric name is empty")
	// ErrEmptyBatch — пакет метрик пуст.
	ErrEmptyBatch = errors.New("service: batch is empty")
)
