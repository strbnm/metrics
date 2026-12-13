// Package handler содержит HTTP-хендлеры сервера метрик.
//
// Хендлеры принимают запросы в двух форматах — с параметрами в URL
// (text/plain) и с JSON-телом — и делегируют работу с хранилищем сервису
// (MetricsService). Маршруты API собираются в cmd/server:
//
//	GET  /                                      — все метрики (HTML)
//	GET  /value/{type}/{name}                   — значение метрики (text/plain)
//	POST /value                                 — значение метрики (JSON)
//	GET  /ping                                  — доступность хранилища
//	POST /update/{type}/{name}/{value}          — обновление метрики (text/plain)
//	POST /update                                — обновление метрики (JSON)
//	POST /updates                               — пакетное обновление (JSON)
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/strbnm/metrics/internal/audit"
	models "github.com/strbnm/metrics/internal/model"
	"github.com/strbnm/metrics/internal/service"
	"go.uber.org/zap"
)

// MetricsService — контракт бизнес-логики над метриками.
// Развязывает хендлеры от реализации сервиса (см. package service)
// и позволяет подменять его в тестах.
type MetricsService interface {
	// UpdateMetric обновляет метрику из строковых параметров (формат URL-запроса).
	UpdateMetric(ctx context.Context, metricType, metricName, valueStr string) error
	// ListAllMetrics возвращает все сохранённые метрики.
	ListAllMetrics(ctx context.Context) ([]models.Metrics, error)
	// GetMetricValue возвращает значение метрики строкой.
	GetMetricValue(ctx context.Context, metricName, metricType string) (string, error)
	// UpdateMetricFromModel обновляет метрику из структуры (JSON API).
	UpdateMetricFromModel(ctx context.Context, m models.Metrics) error
	// GetMetric заполняет m сохранённым значением метрики.
	GetMetric(ctx context.Context, m *models.Metrics) error
	// UpdateMetrics сохраняет пакет метрик.
	UpdateMetrics(ctx context.Context, ms []models.Metrics) error
}

// Pinger — контракт проверки доступности хранилища (БД).
// Используется хендлером GET /ping.
type Pinger interface {
	// Ping возвращает nil, если хранилище доступно.
	Ping(ctx context.Context) error
}

// Auditor — интерфейс публикации событий аудита.
type Auditor interface {
	Publish(event audit.Event)
}

// Handler — набор HTTP-хендлеров сервера метрик.
// Состояния не хранит: все данные проходят через MetricsService.
type Handler struct {
	service MetricsService
	pinger  Pinger
	auditor Auditor // nil, если аудит отключён
	logger  *zap.SugaredLogger
}

// NewHandler создаёт Handler поверх сервиса метрик.
//
// pinger и auditor могут быть nil: без pinger хендлер /ping всегда отвечает
// 500 (БД не настроена), без auditor публикация событий аудита отключена.
func NewHandler(service MetricsService, pinger Pinger, auditor Auditor, logger *zap.SugaredLogger) *Handler {
	return &Handler{
		service: service,
		pinger:  pinger,
		auditor: auditor,
		logger:  logger,
	}

}

// UpdateHandler обрабатывает POST /update/{metricType}/{metricName}/{metricValue} —
// обновление метрики из параметров URL.
//
// Датчик (gauge) перезаписывается, счётчик (counter) увеличивается на дельту.
// Коды ответа: 200 — успех; 400 — некорректный тип или значение;
// 404 — пустое имя метрики; 500 — ошибка хранилища.
func (h *Handler) UpdateHandler(w http.ResponseWriter, r *http.Request) {
	metricType := chi.URLParam(r, "metricType")
	metricName := chi.URLParam(r, "metricName")
	valueStr := chi.URLParam(r, "metricValue")

	err := h.service.UpdateMetric(r.Context(), metricType, metricName, valueStr)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidMetricValue):
			http.Error(w, "Invalid metric value", http.StatusBadRequest)
		case errors.Is(err, service.ErrEmptyMetricName):
			http.Error(w, "Metric name is required", http.StatusNotFound)
		case errors.Is(err, service.ErrEmptyMetricValue):
			http.Error(w, "Metric value is required", http.StatusBadRequest)
		case errors.Is(err, service.ErrInvalidMetricType):
			http.Error(w, "Invalid metric type", http.StatusBadRequest)
		default:
			fmt.Printf("Error update metric: %s", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return
	}

	h.publishAudit(r, []models.Metrics{{ID: metricName, MType: metricType}})

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "OK")
}

// ListAllMetricsHandler обрабатывает GET / — отдаёт все известные метрики
// в теле ответа (text/html), по одной на строку: «имя - значение»,
// отсортированные по имени.
func (h *Handler) ListAllMetricsHandler(w http.ResponseWriter, r *http.Request) {
	metrics, err := h.service.ListAllMetrics(r.Context())
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	textContent := generateMetricsText(metrics)

	_, err = w.Write([]byte(textContent))
	if err != nil {
		http.Error(w, "Failed to send response", http.StatusInternalServerError)
	}
}

// ValueHandler обрабатывает GET /value/{metricType}/{metricName} —
// возвращает текущее значение метрики в теле ответа (text/plain).
// Коды ответа: 200 — успех; 400 — некорректный тип метрики;
// 404 — метрика не найдена.
func (h *Handler) ValueHandler(w http.ResponseWriter, r *http.Request) {
	metricType := chi.URLParam(r, "metricType")
	metricName := chi.URLParam(r, "metricName")

	if metricType != models.Counter && metricType != models.Gauge {
		http.Error(w, "Invalid metric type", http.StatusBadRequest)
		return
	}

	if metricName == "" {
		http.Error(w, "Metric name is required", http.StatusNotFound)
	}

	metricValue, err := h.service.GetMetricValue(r.Context(), metricName, metricType)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, metricValue)
}

func generateMetricsText(metrics []models.Metrics) string {
	var sb strings.Builder
	// Оценка средней длины строки «ID - value\n», чтобы Builder рос один раз
	sb.Grow(len(metrics) * 24)

	// slices.SortFunc не использует reflect, в отличие от sort.Slice
	slices.SortFunc(metrics, func(a, b models.Metrics) int {
		return strings.Compare(a.ID, b.ID)
	})

	for _, metric := range metrics {
		sb.WriteString(metric.ID)
		sb.WriteString(" - ")

		switch metric.MType {
		case models.Gauge:
			if metric.Value != nil {
				// 'g' с точностью -1 — то же представление, что у fmt.Sprint
				sb.WriteString(strconv.FormatFloat(*metric.Value, 'g', -1, 64))
			} else {
				sb.WriteString("NaN")
			}
		case models.Counter:
			if metric.Delta != nil {
				sb.WriteString(strconv.FormatInt(*metric.Delta, 10))
			} else {
				sb.WriteString("NaN")
			}
		default:
			sb.WriteString("unknown")
		}

		sb.WriteByte('\n')
	}

	return sb.String()
}

// UpdateJSONHandler обрабатывает POST /update — обновление метрики из
// JSON-тела запроса (модель models.Metrics). Модель валидируется при
// десериализации: пустой ID или неизвестный тип дают 400.
// Коды ответа: 200 — успех; 400 — некорректное тело или значение; 500 —
// ошибка хранилища.
func (h *Handler) UpdateJSONHandler(w http.ResponseWriter, r *http.Request) {
	var metric models.Metrics

	if err := json.NewDecoder(r.Body).Decode(&metric); err != nil {
		h.logger.Debugw("Error decoding JSON", "error", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	err := h.service.UpdateMetricFromModel(r.Context(), metric)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrEmptyMetricValue):
			http.Error(w, "Metric value is required", http.StatusBadRequest)
		default:
			fmt.Printf("Error update metric: %s", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return
	}

	h.publishAudit(r, []models.Metrics{metric})

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "OK")
}

// ValueJSONHandler обрабатывает POST /value — возвращает метрику в JSON-теле
// ответа. Тип и имя метрики берутся из JSON-тела запроса; в ответе заполняется
// Delta (counter) или Value (gauge).
// Коды ответа: 200 — успех; 400 — некорректное тело или тип; 404 — метрика
// не найдена.
func (h *Handler) ValueJSONHandler(w http.ResponseWriter, r *http.Request) {
	var m models.Metrics

	if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
		h.logger.Debugw("Error decoding JSON", "error", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	err := h.service.GetMetric(r.Context(), &m)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	err = json.NewEncoder(w).Encode(m)
	if err != nil {
		return
	}
}

// Ping обрабатывает GET /ping — проверка доступности хранилища.
// Если БД не настроена (pinger == nil) или недоступна, отвечает 500,
// иначе 200 без тела.
func (h *Handler) Ping(w http.ResponseWriter, r *http.Request) {
	if h.pinger == nil {
		// БД не настроена — возвращаем 500
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if err := h.pinger.Ping(r.Context()); err != nil {
		h.logger.Errorf("db ping failed: %v", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// UpdateBatchJSONHandler обрабатывает POST /updates — пакетное обновление
// метрик из JSON-массива в теле запроса. Батч применяется атомарно:
// при ошибке в любой метрике ни одна не сохраняется.
// Коды ответа: 200 — успех; 400 — некорректное тело, пустой батч или
// некорректная метрика; 500 — ошибка хранилища.
func (h *Handler) UpdateBatchJSONHandler(w http.ResponseWriter, r *http.Request) {
	var metrics []models.Metrics

	if err := json.NewDecoder(r.Body).Decode(&metrics); err != nil {
		h.logger.Errorw("failed to decode batch", "error", err)
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if len(metrics) == 0 {
		http.Error(w, "empty batch", http.StatusBadRequest)
		return
	}

	if err := h.service.UpdateMetrics(r.Context(), metrics); err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidMetricType):
			http.Error(w, "invalid metric type", http.StatusBadRequest)
		case errors.Is(err, service.ErrEmptyMetricName):
			http.Error(w, "empty metric name", http.StatusBadRequest)
		default:
			h.logger.Errorw("failed to save batch", "error", err)
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return
	}

	h.publishAudit(r, metrics)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "OK")
}

func (h *Handler) publishAudit(r *http.Request, metrics []models.Metrics) {
	if h.auditor == nil || len(metrics) == 0 {
		return
	}

	names := make([]string, 0, len(metrics))
	for _, m := range metrics {
		names = append(names, m.ID)
	}

	h.auditor.Publish(audit.NewEvent(names, ClientIP(r)))
}

// ClientIP извлекает IP клиента из RemoteAddr.
// Заголовки вроде X-Forwarded-For не доверяем: их может подделать сам клиент,
// и в аудит попадёт сфальсифицированный адрес.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
