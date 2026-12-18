package models

import (
	"encoding/json"
	"fmt"
)

const (
	// Counter — тип метрики-счётчика: значение int64, увеличивается на дельту.
	Counter = "counter"
	// Gauge — тип метрики-датчика: значение float64, перезаписывается.
	Gauge = "gauge"
)

// Metrics — универсальная модель метрики, общая для агента и сервера:
// используется и в JSON API, и при передаче между внутренними слоями.
//
// Delta и Value объявлены указателями, чтобы отличать нулевое значение («0»)
// от незаданного и не кодировать незаданное поле в JSON (omitempty).
//
// NOTE: для простоты примера модель плоская, без иерархической вложенности.
type Metrics struct {
	// ID — имя метрики.
	ID string `json:"id"`
	// MType — тип метрики: Counter или Gauge.
	MType string `json:"type"`
	// Delta — значение счётчика (заполняется только для Counter).
	Delta *int64 `json:"delta,omitempty"`
	// Value — значение датчика (заполняется только для Gauge).
	Value *float64 `json:"value,omitempty"`
	// Hash — подпись HMAC-SHA256; заполняется при включённом ключе подписи.
	Hash string `json:"hash,omitempty"`
}

// UnmarshalJSON реализует json.Unmarshaler с валидацией: проверяет, что ID
// не пуст, а MType равен Counter или Gauge. При ошибке возвращает
// *ValidationError со списком FieldError по каждому некорректному полю.
func (m *Metrics) UnmarshalJSON(data []byte) error {
	// Аliasing, чтобы избежать рекурсии при вызове json.Unmarshal.
	type MetricAlias Metrics

	// Парсим во временный объект
	alias := new(MetricAlias)
	if err := json.Unmarshal(data, alias); err != nil {
		return fmt.Errorf("JSON parse error: %w", err)
	}

	var vErr ValidationError

	// Валидация ID.
	if alias.ID == "" {
		vErr.Errors = append(vErr.Errors, FieldError{
			Field:   "id",
			Message: "required",
		})
	}

	// Валидация MType.
	switch alias.MType {
	case Counter, Gauge:
		// ок
	default:
		vErr.Errors = append(vErr.Errors, FieldError{
			Field:   "type",
			Message: fmt.Sprintf("invalid value %q, must be %q or %q", alias.MType, Counter, Gauge),
		})
	}

	if len(vErr.Errors) > 0 {
		return &vErr
	}

	// Только после успешной валидации копируем данные в m.
	*m = Metrics(*alias)
	return nil
}
