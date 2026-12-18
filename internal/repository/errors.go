package repository

import "errors"

// Ошибки уровня хранилища. Сервис и хендлеры сопоставляют их через errors.Is.
var (
	// ErrMetricNotFound — метрика с таким именем и типом не сохранена.
	ErrMetricNotFound = errors.New("repository: metric not found")
	// ErrInvalidMetricType — тип метрики не поддерживается хранилищем.
	ErrInvalidMetricType = errors.New("repository: unknown metric type")
	// ErrGaugeMetricIsEmptyValue — для gauge не задано значение Value.
	ErrGaugeMetricIsEmptyValue = errors.New("repository: gauge metric must have a value")
	// ErrCounterMetricIsEmptyValue — для counter не задано значение Delta.
	ErrCounterMetricIsEmptyValue = errors.New("repository: counter metric must have a value")
)
