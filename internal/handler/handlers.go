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

type MetricsService interface {
	UpdateMetric(ctx context.Context, metricType, metricName, valueStr string) error
	ListAllMetrics(ctx context.Context) ([]models.Metrics, error)
	GetMetricValue(ctx context.Context, metricName, metricType string) (string, error)
	UpdateMetricFromModel(ctx context.Context, m models.Metrics) error
	GetMetric(ctx context.Context, m *models.Metrics) error
	UpdateMetrics(ctx context.Context, ms []models.Metrics) error
}

type Pinger interface {
	Ping(ctx context.Context) error
}

// Auditor — интерфейс публикации событий аудита.
type Auditor interface {
	Publish(event audit.Event)
}

type Handler struct {
	service MetricsService
	pinger  Pinger
	auditor Auditor // nil, если аудит отключён
	logger  *zap.SugaredLogger
}

func NewHandler(service MetricsService, pinger Pinger, auditor Auditor, logger *zap.SugaredLogger) *Handler {
	return &Handler{
		service: service,
		pinger:  pinger,
		auditor: auditor,
		logger:  logger,
	}

}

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
